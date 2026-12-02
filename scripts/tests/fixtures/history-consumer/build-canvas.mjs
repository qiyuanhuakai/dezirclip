import { execFileSync } from "node:child_process";
import { MYGO_TOOLKIT, prepareMyGoPatch } from "../../../mygo-surface-patch.mjs";

const [frontend, workspace, output] = process.argv.slice(2);
const run = (command, args, options) => execFileSync(command, args, { ...options, encoding: "utf8" });
const patch = prepareMyGoPatch({
  run, go: "go", moduleRoot: frontend, outputRoot: workspace, env: process.env,
});
run("go", ["mod", "edit", `-replace=${MYGO_TOOLKIT.module}@${MYGO_TOOLKIT.version}=${patch.patchedModule}`], { cwd: workspace });
execFileSync("go", ["build", "-mod=mod", "-tags", "history_canvas", "-o", output, "."], { cwd: workspace, stdio: "inherit" });
patch.verifyUnchanged();
console.log(`Self-drawn fixture uses MyGo ${patch.proof.version} with patch ${patch.proof.id}`);
