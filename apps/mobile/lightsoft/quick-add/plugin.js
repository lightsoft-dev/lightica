// Lightsoft fork (LIGH-834): compiles the Shortcuts action into the app target.
//
// App Intents are only discovered in the target that declares them, so the
// Swift sources cannot ship as a pod. `ios/` is generated, so on every prebuild
// this copies them next to AppDelegate and registers them once in the Xcode
// project. `scripts/ios-run.sh` prebuilds before each run, which keeps the
// copies current.
const fs = require("node:fs");
const path = require("node:path");
const { IOSConfig, withXcodeProject } = require("expo/config-plugins");

const SOURCES = ["LighticaQuickAddCore.swift", "LighticaQuickAddIntent.swift"];

module.exports = function withLighticaQuickAdd(config) {
  return withXcodeProject(config, (cfg) => {
    const { platformProjectRoot, projectName } = cfg.modRequest;
    for (const file of SOURCES) {
      fs.copyFileSync(
        path.join(__dirname, "native", file),
        path.join(platformProjectRoot, projectName, file),
      );
      const filepath = `${projectName}/${file}`;
      if (!cfg.modResults.hasFile(filepath)) {
        cfg.modResults = IOSConfig.XcodeUtils.addBuildSourceFileToGroup({
          filepath,
          groupName: projectName,
          project: cfg.modResults,
        });
      }
    }
    return cfg;
  });
};
