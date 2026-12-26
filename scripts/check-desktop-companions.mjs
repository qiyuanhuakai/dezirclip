import { execFileSync } from "node:child_process";

const metadata = JSON.parse(execFileSync("cargo", ["metadata", "--locked", "--no-deps", "--format-version", "1"], { encoding: "utf8" }));
for (const [name, owner] of [["dzc", "dzc-cli"], ["dzc-service", "dzc-service"]]) {
  const producers = metadata.packages.flatMap(pkg => pkg.targets.filter(target =>
    target.name === name && target.kind.includes("bin")).map(() => pkg.name));
  if (producers.length !== 1 || producers[0] !== owner) throw new Error(`Expected one ${name} binary from ${owner}`);
}
const legacy = metadata.packages.filter(pkg => pkg.name === "dezirclip" || pkg.dependencies.some(d => d.name === "tauri" || d.name.startsWith("tauri-plugin-")));
if (legacy.length) throw Error("Native workspace contains a retired WebView dependency");
