package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/shuymn/kastty/internal/cli"
	"github.com/shuymn/kastty/internal/host"
	"github.com/shuymn/kastty/internal/protocol"
	"github.com/shuymn/kastty/internal/server"
	"github.com/shuymn/kastty/web"
)

var version, commit string

const shutdownGrace = 3 * time.Second

const readHeaderTimeout = 10 * time.Second

const signalExitBase = 128

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	ctx := context.Background()
	opts, err := cli.Parse(args, os.Getenv)
	switch {
	case errors.Is(err, cli.ErrHelp):
		fmt.Fprint(stdout, cli.Usage)
		return 0
	case errors.Is(err, cli.ErrVersion):
		fmt.Fprintln(stdout, cli.Version(version, commit))
		return 0
	case err != nil:
		fmt.Fprintf(stderr, "error: %v\n\n%s", err, cli.Usage)
		return 1
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", opts.Port))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		panic(fmt.Sprintf("tcp listener has a %T address", ln.Addr()))
	}
	port := addr.Port

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)

	h, err := host.Start(host.Config{
		Argv: opts.Argv,
		Env:  os.Environ(),
		View: protocol.ViewConfig{FontFamily: opts.FontFamily, Scrollback: opts.Scrollback},
	})
	if err != nil {
		ln.Close()
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	assets, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		panic(err)
	}
	token := newToken()
	srv := &http.Server{
		Handler:           server.New(h, token, port, assets),
		ReadHeaderTimeout: readHeaderTimeout,
	}
	go func() { _ = srv.Serve(ln) }()

	url := fmt.Sprintf("http://127.0.0.1:%d/#%s", port, token)
	fmt.Fprintln(stdout, url)
	if opts.Open {
		openBrowser(ctx, url)
	}

	var code int
	select {
	case <-h.Main().Done():
		code = h.Main().ExitCode()
	case sig := <-signals:
		code = 1
		if s, ok := sig.(syscall.Signal); ok {
			code = signalExitBase + int(s)
		}
	}

	h.Shutdown(shutdownGrace)
	_ = srv.Close()
	return code
}

func newToken() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func openBrowser(ctx context.Context, url string) {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd := exec.CommandContext(ctx, name, url)
	if err := cmd.Start(); err != nil {
		return
	}
	go func() { _ = cmd.Wait() }()
}
