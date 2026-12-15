// Lightsoft fork (LIGH-1482): adds the widget extension (home screen and lock
// screen) whose widget opens the new-task screen. Applied to
// the Lightica build only (lightsoft/app-config.js), so upstream's Multica
// build gains no extension and needs no extra bundle id to sign.
//
// `ios/` is generated, so every prebuild rewrites ios/LighticaWidget/ (the
// Swift source, the localized strings, an Info.plist carrying the app's URL
// scheme and version, and an asset catalog with the Lightica mark) and
// re-applies the settings that follow the app config: bundle id, team,
// deployment target. The target itself is added once; a prebuild over an
// existing ios/ finds it by name.
//
// The project objects are written directly rather than through the `xcode`
// package's path-based helpers, which treat two files with the same relative
// path as one. For the same reason the strings files are referenced from the
// project root: ../quick-add/plugin.js adds the app's own
// ko.lproj/Localizable.strings with `addFile`, which skips (and then fails on)
// a path already in the project, and mods run in reverse plugin order, so
// this plugin's files are in the project first.
const fs = require("node:fs");
const path = require("node:path");
const { withXcodeProject } = require("expo/config-plugins");

const TARGET = "LighticaWidget";
const NATIVE = path.join(__dirname, "native");
const SOURCE = "LighticaWidget.swift";
const INTENT = "LighticaControlIntent.swift";
const STRINGS = "Localizable.strings";
const MARK = path.join(__dirname, "..", "..", "assets", "lightica", "splash.png");

const quote = (value) => `"${value}"`;
const unquote = (value) => (typeof value === "string" ? value.replace(/^"(.*)"$/, "$1") : value);
const escapeXml = (value) =>
  String(value).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

function infoPlist({ displayName, scheme, version, build }) {
  return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>$(DEVELOPMENT_LANGUAGE)</string>
  <key>CFBundleDisplayName</key>
  <string>${escapeXml(displayName)}</string>
  <key>CFBundleExecutable</key>
  <string>$(EXECUTABLE_NAME)</string>
  <key>CFBundleIdentifier</key>
  <string>$(PRODUCT_BUNDLE_IDENTIFIER)</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>$(PRODUCT_NAME)</string>
  <key>CFBundlePackageType</key>
  <string>$(PRODUCT_BUNDLE_PACKAGE_TYPE)</string>
  <key>CFBundleShortVersionString</key>
  <string>${escapeXml(version)}</string>
  <key>CFBundleVersion</key>
  <string>${escapeXml(build)}</string>
  <key>LighticaAppURLScheme</key>
  <string>${escapeXml(scheme)}</string>
  <key>NSExtension</key>
  <dict>
    <key>NSExtensionPointIdentifier</key>
    <string>com.apple.widgetkit-extension</string>
  </dict>
</dict>
</plist>
`;
}

/** Writes ios/LighticaWidget/. Every file here is generated. */
function writeFiles(dir, plist) {
  fs.rmSync(dir, { recursive: true, force: true });
  fs.mkdirSync(dir, { recursive: true });
  for (const file of [SOURCE, INTENT]) {
    fs.copyFileSync(path.join(NATIVE, file), path.join(dir, file));
  }
  fs.writeFileSync(path.join(dir, "Info.plist"), infoPlist(plist));
  for (const lproj of languages()) {
    fs.mkdirSync(path.join(dir, lproj), { recursive: true });
    fs.copyFileSync(path.join(NATIVE, lproj, STRINGS), path.join(dir, lproj, STRINGS));
  }

  const assets = path.join(dir, "Assets.xcassets");
  const mark = path.join(assets, "LighticaMark.imageset");
  fs.mkdirSync(mark, { recursive: true });
  const info = { author: "expo", version: 1 };
  fs.writeFileSync(path.join(assets, "Contents.json"), JSON.stringify({ info }, null, 2));
  fs.copyFileSync(MARK, path.join(mark, "mark.png"));
  fs.writeFileSync(
    path.join(mark, "Contents.json"),
    JSON.stringify(
      {
        images: [{ idiom: "universal", scale: "3x", filename: "mark.png" }],
        info,
        properties: { "template-rendering-intent": "template" },
      },
      null,
      2,
    ),
  );
}

function languages() {
  return fs
    .readdirSync(NATIVE)
    .filter((name) => name.endsWith(".lproj"))
    .sort();
}

function nativeTargets(project) {
  const section = project.pbxNativeTargetSection();
  return Object.keys(section)
    .filter((key) => !key.endsWith("_comment"))
    .map((uuid) => ({ uuid, target: section[uuid] }));
}

function findTarget(project, name) {
  return nativeTargets(project).find(({ target }) => unquote(target.name) === name);
}

function configurations(project, target) {
  const list = project.pbxXCConfigurationList()[target.buildConfigurationList];
  const section = project.pbxXCBuildConfigurationSection();
  return list.buildConfigurations.map(({ value }) => section[value]);
}

function addFileReference(project, { filePath, name, type, sourceTree = "<group>" }) {
  const uuid = project.generateUuid();
  const section = project.pbxFileReferenceSection();
  section[uuid] = {
    isa: "PBXFileReference",
    lastKnownFileType: type,
    ...(name ? { name: quote(name) } : {}),
    path: quote(filePath),
    sourceTree: quote(sourceTree),
  };
  section[`${uuid}_comment`] = name ?? filePath;
  return uuid;
}

function addPhase(project, target, isa, name, files) {
  const objects = project.hash.project.objects;
  objects[isa] ??= {};
  const phase = project.generateUuid();
  objects[isa][phase] = {
    isa,
    buildActionMask: 2147483647,
    files: files.map(({ ref, comment }) => {
      const uuid = project.generateUuid();
      const section = project.pbxBuildFileSection();
      section[uuid] = { isa: "PBXBuildFile", fileRef: ref, fileRef_comment: comment };
      section[`${uuid}_comment`] = `${comment} in ${name}`;
      return { value: uuid, comment: `${comment} in ${name}` };
    }),
    runOnlyForDeploymentPostprocessing: 0,
  };
  objects[isa][`${phase}_comment`] = name;
  target.buildPhases.push({ value: phase, comment: name });
}

function addWidgetTarget(project, { app, bundleId }) {
  const objects = project.hash.project.objects;
  objects.PBXTargetDependency ??= {};
  objects.PBXContainerItemProxy ??= {};

  // Target, Debug/Release configurations, product, the app's dependency on it,
  // and a copy phase in the app that embeds it into PlugIns.
  const { uuid, pbxNativeTarget: target } = project.addTarget(
    TARGET,
    "app_extension",
    TARGET,
    bundleId,
  );

  // The product reference: `xcode` also writes its unset fields as the
  // literal `undefined`.
  const product = `${TARGET}.appex`;
  const productRef = project.pbxFileReferenceSection()[target.productReference];
  for (const [key, value] of Object.entries(productRef)) {
    if (value === undefined || value === "undefined") delete productRef[key];
  }
  productRef.path = quote(product);
  for (const [key, file] of Object.entries(project.pbxBuildFileSection())) {
    if (typeof file === "object" && file.fileRef === target.productReference) {
      file.fileRef_comment = product;
      file.settings = { ATTRIBUTES: ["RemoveHeadersOnCopy"] };
      project.pbxBuildFileSection()[`${key}_comment`] = `${product} in Embed Foundation Extensions`;
    }
  }
  const copyPhases = objects.PBXCopyFilesBuildPhase;
  for (const phase of app.target.buildPhases) {
    if (copyPhases[phase.value] && phase.comment === "Copy Files") {
      copyPhases[phase.value].name = quote("Embed Foundation Extensions");
      copyPhases[`${phase.value}_comment`] = "Embed Foundation Extensions";
      phase.comment = "Embed Foundation Extensions";
      for (const file of copyPhases[phase.value].files) {
        file.comment = `${product} in Embed Foundation Extensions`;
      }
    }
  }

  // ios/LighticaWidget/ as a group under the project root.
  const group = project.pbxCreateGroup(TARGET, TARGET);
  const groups = project.hash.project.objects.PBXGroup;
  const mainGroup = project.getFirstProject().firstProject.mainGroup;
  groups[mainGroup].children.push({ value: group, comment: TARGET });
  const add = (child, comment) => groups[group].children.push({ value: child, comment });

  const source = addFileReference(project, { filePath: SOURCE, type: "sourcecode.swift" });
  add(source, SOURCE);
  add(addFileReference(project, { filePath: "Info.plist", type: "text.plist.xml" }), "Info.plist");
  const assets = addFileReference(project, {
    filePath: "Assets.xcassets",
    type: "folder.assetcatalog",
  });
  add(assets, "Assets.xcassets");

  // One localized resource with a child per language, as in ../quick-add/plugin.js.
  const strings = project.pbxCreateVariantGroup(STRINGS);
  add(strings, STRINGS);
  const variants = project.hash.project.objects.PBXVariantGroup[strings].children;
  for (const lproj of languages()) {
    const language = lproj.replace(/\.lproj$/, "");
    const ref = addFileReference(project, {
      filePath: `${TARGET}/${lproj}/${STRINGS}`,
      name: language,
      type: "text.plist.strings",
      sourceTree: "SOURCE_ROOT",
    });
    variants.push({ value: ref, comment: language });
    project.addKnownRegion(language);
  }

  addPhase(project, target, "PBXSourcesBuildPhase", "Sources", [{ ref: source, comment: SOURCE }]);
  addPhase(project, target, "PBXFrameworksBuildPhase", "Frameworks", []);
  addPhase(project, target, "PBXResourcesBuildPhase", "Resources", [
    { ref: assets, comment: "Assets.xcassets" },
    { ref: strings, comment: STRINGS },
  ]);

  return { uuid, target };
}

// The control is rendered in the extension, but iOS must also find its
// OpenIntent in the app. Repair existing widget targets on prebuild, too.
function addControlIntent(project, app, widget) {
  const group = project.pbxGroupByName(TARGET);
  let ref = group.children.find(({ comment }) => comment === INTENT)?.value;
  if (!ref) {
    ref = addFileReference(project, { filePath: INTENT, type: "sourcecode.swift" });
    group.children.push({ value: ref, comment: INTENT });
  }
  const files = project.pbxBuildFileSection();
  for (const { uuid: target } of [app, widget]) {
    const sources = project.pbxSourcesBuildPhaseObj(target);
    if (sources.files.some(({ value }) => files[value].fileRef === ref)) continue;
    const file = { uuid: project.generateUuid(), fileRef: ref, basename: INTENT, group: "Sources", target };
    project.addToPbxBuildFileSection(file);
    project.addToPbxSourcesBuildPhase(file);
  }
}

function applySettings(project, widget, { app, bundleId, teamId }) {
  const appSettings = configurations(project, app.target)[0].buildSettings;
  for (const config of configurations(project, widget.target)) {
    const debug = unquote(config.name) === "Debug";
    const settings = config.buildSettings;
    delete settings.GCC_PREPROCESSOR_DEFINITIONS;
    Object.assign(settings, {
      APPLICATION_EXTENSION_API_ONLY: "YES",
      CLANG_ENABLE_MODULES: "YES",
      CODE_SIGN_STYLE: "Automatic",
      GENERATE_INFOPLIST_FILE: "NO",
      INFOPLIST_FILE: `${TARGET}/Info.plist`,
      IPHONEOS_DEPLOYMENT_TARGET: appSettings.IPHONEOS_DEPLOYMENT_TARGET,
      LD_RUNPATH_SEARCH_PATHS: quote("$(inherited) @executable_path/Frameworks @executable_path/../../Frameworks"),
      PRODUCT_BUNDLE_IDENTIFIER: quote(bundleId),
      PRODUCT_NAME: quote("$(TARGET_NAME)"),
      SKIP_INSTALL: "YES",
      SWIFT_ACTIVE_COMPILATION_CONDITIONS: quote(debug ? "DEBUG LIGHTICA_WIDGET" : "LIGHTICA_WIDGET"),
      SWIFT_EMIT_LOC_STRINGS: "YES",
      SWIFT_VERSION: "5.0",
      TARGETED_DEVICE_FAMILY: appSettings.TARGETED_DEVICE_FAMILY,
      ...(debug
        ? { SWIFT_OPTIMIZATION_LEVEL: quote("-Onone") }
        : { SWIFT_COMPILATION_MODE: "wholemodule", SWIFT_OPTIMIZATION_LEVEL: quote("-O") }),
    });
    if (teamId) settings.DEVELOPMENT_TEAM = teamId;
    else delete settings.DEVELOPMENT_TEAM;
  }
}

module.exports = function withLighticaWidget(config) {
  return withXcodeProject(config, (cfg) => {
    const { platformProjectRoot, projectName } = cfg.modRequest;
    const appBundleId = cfg.ios?.bundleIdentifier;
    if (!appBundleId) throw new Error("withLighticaWidget: ios.bundleIdentifier is not set");
    const bundleId = `${appBundleId}.widget`;

    writeFiles(path.join(platformProjectRoot, TARGET), {
      displayName: cfg.name,
      scheme: appBundleId,
      version: cfg.version ?? "1.0.0",
      build: cfg.ios?.buildNumber ?? "1",
    });

    const project = cfg.modResults;
    const app = findTarget(project, projectName);
    if (!app) throw new Error(`withLighticaWidget: app target ${projectName} not found`);
    const widget = findTarget(project, TARGET) ?? addWidgetTarget(project, { app, bundleId });
    addControlIntent(project, app, widget);
    applySettings(project, widget, { app, bundleId, teamId: cfg.ios?.appleTeamId });
    return cfg;
  });
};
