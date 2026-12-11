import { build } from "esbuild";
import JavaScriptObfuscator from "javascript-obfuscator";
import { createHash } from "node:crypto";
import { fileURLToPath } from "node:url";
import { readFile, readdir, unlink, writeFile } from "node:fs/promises";

const root = fileURLToPath(new URL("./", import.meta.url));
const notices = await Promise.all(["react", "react-dom", "scheduler"].map(name =>
  readFile(new URL("./node_modules/" + name + "/LICENSE", import.meta.url), "utf8")));
const joseNotice = await readFile(new URL("./node_modules/jose/LICENSE.md", import.meta.url), "utf8");
const bundled = { banner: { js: "/*! React, React DOM, Scheduler, jose\n" + [...new Set(notices), joseNotice].join("\n") + "*/" } };
const common = {
  absWorkingDir: root, bundle: true, jsx: "automatic", target: "es2022",
  define: { "process.env.NODE_ENV": '"production"' },
};

async function buildEntry(entry, outfile, options) {
  // Transform Sieve's own code once, then let esbuild link the host or bundled dependencies.
  const { outputFiles } = await build({ ...common, entryPoints: [entry],
    packages: "external", format: "esm", write: false });
  const code = JavaScriptObfuscator.obfuscate(outputFiles[0].text, {
    target: "browser-no-eval", seed: 1337, ignoreImports: true,
    stringArrayEncoding: ["base64"], stringArrayThreshold: 1, stringArrayRotate: false,
  }).getObfuscatedCode();
  return build({ ...common, ...options, stdin: { contents: code, resolveDir: root },
    outfile, minify: true });
}

await buildEntry("src/index.ts", "dist/index.js", { format: "esm", packages: "external" });
await buildEntry("react-demo.tsx", "../examples/demo/public/react.js", { ...bundled, format: "esm" });
await buildEntry("html-demo.js", "../examples/demo/public/html-demo.js", { format: "iife" });

const widget = await buildEntry("src/widget.tsx", "widget.js", {
  ...bundled, format: "iife", globalName: "Sieve", write: false,
});
const script = widget.outputFiles[0].contents;
const hash = createHash("sha256").update(script).digest("hex").slice(0, 32);
const filename = `widget.${hash}.js`;
const assets = new URL("../assets/", import.meta.url);
const template = await readFile(new URL("./index.html", import.meta.url), "utf8");
const demo = new URL("../examples/demo/public/index.html", import.meta.url);
await writeFile(new URL(filename, assets), script);
await writeFile(demo, template.replace("{{widgetFilename}}", filename));

// Keep only the current bundle in the Go package.
for (const name of await readdir(assets)) {
  if (name !== filename && /^widget\.[0-9a-f]{32}\.js$/.test(name)) {
    await unlink(new URL(name, assets));
  }
}

