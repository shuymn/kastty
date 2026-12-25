import { mkdir, readdir, rm } from "node:fs/promises";
import { basename, dirname, join } from "node:path";

const WEB_DIR = import.meta.dir;
const DIST_DIR = join(WEB_DIR, "dist");
const FONTS_OUT_DIR = join(DIST_DIR, "fonts");
const NERD_FONT_FILE = "SymbolsNerdFontMono-Regular.woff2";
const NERD_FONT_FACE = `
@font-face {
  font-family: 'Symbols Nerd Font Mono';
  font-style: normal;
  font-display: swap;
  font-weight: 400;
  src: url(/fonts/${NERD_FONT_FILE}) format('woff2');
}
`;

async function cleanDist(): Promise<void> {
  await mkdir(DIST_DIR, { recursive: true });
  for (const entry of await readdir(DIST_DIR)) {
    if (entry !== ".gitkeep") await rm(join(DIST_DIR, entry), { recursive: true, force: true });
  }
}

async function bundlePage(): Promise<void> {
  await Bun.build({
    entrypoints: [join(WEB_DIR, "index.html")],
    outdir: DIST_DIR,
    target: "browser",
    minify: true,
    publicPath: "/",
    naming: {
      entry: "[name].[ext]",
      chunk: "assets/[name]-[hash].[ext]",
      asset: "assets/[name]-[hash].[ext]",
    },
  });
}

// Bun's CSS bundler inlines small WOFF2 files; the view serves font subsets separately (bun#24599).
async function copyFonts(): Promise<void> {
  await mkdir(FONTS_OUT_DIR, { recursive: true });

  const mPlusCssPath = Bun.resolveSync("@fontsource-variable/m-plus-1-code/index.css", WEB_DIR);
  const mPlusFilesDir = join(dirname(mPlusCssPath), "files");
  const mPlusFiles = (await readdir(mPlusFilesDir)).filter((name) => name.endsWith(".woff2"));
  await Promise.all(
    mPlusFiles.map((name) => Bun.write(join(FONTS_OUT_DIR, name), Bun.file(join(mPlusFilesDir, name)))),
  );

  const mPlusCss = await Bun.file(mPlusCssPath).text();
  const css = mPlusCss.replaceAll("url(./files/", "url(/fonts/") + NERD_FONT_FACE;
  await Bun.write(join(FONTS_OUT_DIR, "fonts.css"), css);

  await Bun.write(join(FONTS_OUT_DIR, NERD_FONT_FILE), Bun.file(join(WEB_DIR, "fonts", NERD_FONT_FILE)));
}

await cleanDist();
await bundlePage();
await copyFonts();
console.log(`Built ${basename(WEB_DIR)}/${basename(DIST_DIR)}`);
