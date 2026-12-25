package pty

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const drainTimeout = 200 * time.Millisecond

const killGrace = 2 * time.Second

const signalExitBase = 128

var errEmptyCommand = errors.New("pty: empty command")

type PTY struct {
	cmd    *exec.Cmd
	master *os.File

	exited   chan struct{}
	exitCode int

	closeOnce sync.Once
}

func Start(argv []string, env []string, cols, rows int) (*PTY, error) {
	if len(argv) == 0 {
		return nil, errEmptyCommand
	}
	master, slave, err := open(cols, rows)
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", argv[0], err)
	}
	defer slave.Close()
	//nolint:gosec // G204: running the user's command is the point
	cmd := exec.CommandContext(context.Background(), argv[0], argv[1:]...)
	cmd.Env = make([]string, len(env)+1)
	copy(cmd.Env, env)
	cmd.Env[len(env)] = "TERM=xterm-256color"
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		_ = master.Close()
		return nil, fmt.Errorf("start %s: %w", argv[0], err)
	}
	p := &PTY{cmd: cmd, master: master, exited: make(chan struct{})}
	go p.wait()
	return p, nil
}

func exitCode(state *os.ProcessState) int {
	if state == nil {
		return 1
	}
	if ws, ok := state.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return signalExitBase + int(ws.Signal())
	}
	return state.ExitCode()
}

func (p *PTY) Read(b []byte) (int, error) {
	return p.master.Read(b) //nolint:wrapcheck // io.Reader: io.EOF passes through as is
}

func (p *PTY) Write(b []byte) (int, error) {
	return p.master.Write(b) //nolint:wrapcheck // io.Writer: errors pass through as is
}

func (p *PTY) Resize(cols, rows int) error {
	conn, err := p.master.SyscallConn()
	if err != nil {
		return fmt.Errorf("resize: %w", err)
	}
	var sizeErr error
	if err := conn.Control(func(fd uintptr) {
		sizeErr = setSize(int(fd), cols, rows)
	}); err != nil {
		return fmt.Errorf("resize: %w", err)
	}
	return sizeErr
}

func (p *PTY) ExitCode() int {
	<-p.exited
	return p.exitCode
}

func (p *PTY) CloseAfterDrain(readDone <-chan struct{}) {
	<-p.exited
	select {
	case <-readDone:
	case <-time.After(drainTimeout):
	}
	p.close()
}

func (p *PTY) Kill() {
	pid := p.cmd.Process.Pid
	_ = unix.Kill(-pid, unix.SIGHUP)
	select {
	case <-p.exited:
	case <-time.After(killGrace):
		_ = unix.Kill(-pid, unix.SIGKILL)
		<-p.exited
	}
	p.close()
}

func (p *PTY) wait() {
	_ = p.cmd.Wait()
	p.exitCode = exitCode(p.cmd.ProcessState)
	close(p.exited)
}

func (p *PTY) close() {
	p.closeOnce.Do(func() { _ = p.master.Close() })
}
