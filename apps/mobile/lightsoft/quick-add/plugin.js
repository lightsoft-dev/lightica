// Lightsoft fork (LIGH-834): compiles the Shortcuts action into the app target.
//
// App Intents are only discovered in the target that declares them, so the
// Swift sources cannot ship as a pod. `ios/` is generated, so on every prebuild
// this copies them next to AppDelegate and registers them once in the Xcode
// project. `scripts/ios-run.sh` prebuilds before each run, which keeps the
// copies current.
//
// Each .strings file goes in as ONE localized resource (a variant group with a
// child per language). Xcode only builds the Siri and Spotlight phrase data
// when the target has exactly one AppShortcuts.strings resource, so adding the
// languages as separate files silently drops every App Shortcut phrase.
const fs = require("node:fs");
const path = require("node:path");
const { IOSConfig, withXcodeProject } = require("expo/config-plugins");

const NATIVE = path.join(__dirname, "native");
const SOURCES = ["LighticaQuickAddCore.swift", "LighticaQuickAddIntent.swift"];

// { "AppShortcuts.strings": ["en.lproj", "ko.lproj"], ... }
function stringsFiles() {
  const byFile = {};
  for (const dir of fs.readdirSync(NATIVE).filter((name) => name.endsWith(".lproj")).sort()) {
    for (const file of fs.readdirSync(path.join(NATIVE, dir)).sort()) {
      (byFile[file] ??= []).push(dir);
    }
  }
  return byFile;
}

function addLocalizedResource(project, groupName, file, dirs) {
  const group = IOSConfig.XcodeUtils.ensureGroupRecursively(project, groupName);
  if (group.children.some(({ comment }) => comment === file)) return;

  const variantGroup = project.pbxCreateVariantGroup(file);
  group.children.push({ value: variantGroup, comment: file });
  for (const dir of dirs) {
    const language = dir.replace(/\.lproj$/, "");
    const ref = project.addFile(path.join(dir, file), variantGroup, {
      lastKnownFileType: "text.plist.strings",
    });
    project.pbxFileReferenceSection()[ref.fileRef].name = language;
    project.addKnownRegion(language);
  }

  const buildFile = {
    uuid: project.generateUuid(),
    fileRef: variantGroup,
    basename: file,
    group: "Resources",
  };
  project.addToPbxBuildFileSection(buildFile);
  project.addToPbxResourcesBuildPhase(buildFile);
}

module.exports = function withLighticaQuickAdd(config) {
  return withXcodeProject(config, (cfg) => {
    const { platformProjectRoot, projectName } = cfg.modRequest;
    for (const file of SOURCES) {
      fs.copyFileSync(path.join(NATIVE, file), path.join(platformProjectRoot, projectName, file));
      const filepath = `${projectName}/${file}`;
      if (!cfg.modResults.hasFile(filepath)) {
        cfg.modResults = IOSConfig.XcodeUtils.addBuildSourceFileToGroup({
          filepath,
          groupName: projectName,
          project: cfg.modResults,
        });
      }
    }

    const supporting = path.join(platformProjectRoot, projectName, "Supporting");
    for (const [file, dirs] of Object.entries(stringsFiles())) {
      for (const dir of dirs) {
        fs.mkdirSync(path.join(supporting, dir), { recursive: true });
        fs.copyFileSync(path.join(NATIVE, dir, file), path.join(supporting, dir, file));
      }
      addLocalizedResource(cfg.modResults, `${projectName}/Supporting`, file, dirs);
    }
    return cfg;
  });
};
