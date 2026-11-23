/**
 * Bundles qe-runner/runner.ts against a cloned Voulk/QuestionablyEpic repository into a single
 * self-contained Node.js CommonJS bundle (/out/qe-runner.cjs) with lightweight shims for browser-only
 * modules that are unused in headless TopGear evaluation.
 */
import * as esbuild from "esbuild";
import * as fs from "fs";
import * as path from "path";

const qeRoot = process.env.QE_SRC_DIR || "/src/qe/src";
const outFile = process.env.OUT_FILE || "/out/qe-runner.cjs";
const entryFile = path.resolve(process.cwd(), "runner.ts");

const browserShimsPlugin = {
  name: "qe-node-shims",
  setup(build) {
    // Redirect browser-only / UI-only / unused IDE-autoimport packages to lightweight Node stubs.
    const stubModules = new Set([
      "typescript",
      "local-storage",
      "react",
      "react-dom",
      "react-redux",
      "react-i18next",
      "i18next",
      "axios",
      "@sentry/browser",
      "@sentry/react",
      "react-ga",
    ]);

    build.onResolve({ filter: /^[^./]/ }, (args) => {
      const rootPkg = args.path.startsWith("@")
        ? args.path.split("/").slice(0, 2).join("/")
        : args.path.split("/")[0];

      if (stubModules.has(rootPkg)) {
        return { path: args.path, namespace: "qe-stub" };
      }

      // Resolve QE Live's TypeScript baseUrl ("src/") absolute imports like "General/...", "Retail/...", "Databases/...", "Classic/...", "locale/..."
      const qePrefixes = ["General/", "Retail/", "Databases/", "Classic/", "locale/", "Redux/", "Images/"];
      if (qePrefixes.some((p) => args.path.startsWith(p))) {
        const candidate = path.join(qeRoot, args.path);
        return build.resolve(candidate, {
          resolveDir: qeRoot,
          kind: args.kind,
        });
      }
      return null;
    });

    // Work around upstream QE Live JS files that assign to `const healingVal` (CRA Babel allows it, esbuild rejects it).
    build.onLoad({ filter: /Ramps\.js$/ }, (args) => {
      const contents = fs
        .readFileSync(args.path, "utf8")
        .replace(/\bconst\s+healingVal\b/g, "let healingVal");
      return { contents, loader: "js" };
    });

    // Work around upstream QE Live dangling named imports (CRA Webpack emits warnings; esbuild errors).
    const missingExportPatches = [
      { match: /RampBase\.js$/, symbol: "GLOBALCONST", loader: "js" },
      { match: /DiscRampUtilities\.js$/, symbol: "runCastSequence", loader: "js" },
      { match: /ClassicEffectUtilities\.ts$/, symbol: "getGenericThroughputEffect", loader: "ts" },
    ];
    for (const patch of missingExportPatches) {
      build.onLoad({ filter: patch.match }, (args) => {
        let contents = fs.readFileSync(args.path, "utf8");
        const exportRe = new RegExp(`\\bexport\\s+(?:const|let|var|function|class|\\{[^}]*)\\s*\\b${patch.symbol}\\b`);
        if (!exportRe.test(contents)) {
          const declRe = new RegExp(`(?:^|\\r?\\n)\\s*(?:const|let|var|function|class)\\s+${patch.symbol}\\b|(?:^|\\r?\\n)\\s*import\\s+[^\\n]*\\b${patch.symbol}\\b`);
          if (declRe.test(contents)) {
            contents += `\nexport { ${patch.symbol} };\n`;
          } else {
            contents += `\nexport const ${patch.symbol} = undefined;\n`;
          }
        }
        return { contents, loader: patch.loader };
      });
    }

    // Stub non-JS image/css assets if any utility imports them.
    build.onResolve({ filter: /\.(png|jpe?g|gif|svg|webp|css)$/ }, (args) => ({
      path: args.path,
      namespace: "qe-asset",
    }));
    build.onLoad({ filter: /.*/, namespace: "qe-asset" }, () => ({
      contents: "export default '';",
      loader: "js",
    }));

    build.onLoad({ filter: /.*/, namespace: "qe-stub" }, (args) => {
      if (args.path === "local-storage") {
        return {
          contents: `
            const store = {};
            const fn = (k, v) => (v === undefined ? store[k] : (store[k] = v));
            fn.get = (k) => store[k];
            fn.set = (k, v) => { store[k] = v; return true; };
            fn.remove = (k) => { delete store[k]; };
            export default fn;
            export const get = fn.get;
            export const set = fn.set;
            export const remove = fn.remove;
          `,
          loader: "js",
        };
      }
      if (args.path === "i18next") {
        return {
          contents: `
            const i18n = { t: (k) => k, language: "en", use: () => i18n, init: () => i18n };
            export default i18n;
          `,
          loader: "js",
        };
      }
      if (args.path === "typescript") {
        return {
          contents: `export const createModifiersFromModifierFlags = () => []; export default {};`,
          loader: "js",
        };
      }
      return {
        contents: `
          const noop = () => ({});
          export default noop;
          export const useDispatch = () => noop;
          export const useSelector = () => ({});
          export const useTranslation = () => ({ t: (k) => k });
        `,
        loader: "js",
      };
    });
  },
};

await esbuild.build({
  entryPoints: [entryFile],
  bundle: true,
  platform: "node",
  target: "node22",
  format: "cjs",
  outfile: outFile,
  plugins: [browserShimsPlugin],
  logLevel: "info",
});

console.log(`Built QE Live runner bundle -> ${outFile}`);
