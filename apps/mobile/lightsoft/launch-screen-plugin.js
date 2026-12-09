// Lightsoft fork (LIGH-834): puts the Lightica mark on the launch screen.
//
// The prebuild template's SplashScreen.storyboard centres an image named
// "SplashScreen" on the system background, and nothing in this app supplies
// that image, so upstream launches on a blank screen. This writes the image
// set, with a white mark for dark mode, instead of adding a native dependency
// for it. Applied only to the Lightica build (lightsoft/app-config.js).
const fs = require("node:fs");
const path = require("node:path");
const { withDangerousMod } = require("expo/config-plugins");

const ASSETS = path.join(__dirname, "..", "assets", "lightica");

module.exports = function withLighticaLaunchScreen(config) {
  return withDangerousMod(config, [
    "ios",
    (cfg) => {
      const { platformProjectRoot, projectName } = cfg.modRequest;
      const imageset = path.join(
        platformProjectRoot,
        projectName,
        "Images.xcassets",
        "SplashScreen.imageset",
      );
      fs.mkdirSync(imageset, { recursive: true });
      fs.copyFileSync(path.join(ASSETS, "splash.png"), path.join(imageset, "light.png"));
      fs.copyFileSync(path.join(ASSETS, "splash-dark.png"), path.join(imageset, "dark.png"));
      const dark = [{ appearance: "luminosity", value: "dark" }];
      fs.writeFileSync(
        path.join(imageset, "Contents.json"),
        JSON.stringify(
          {
            images: [
              { idiom: "universal", scale: "3x", filename: "light.png" },
              { idiom: "universal", scale: "3x", filename: "dark.png", appearances: dark },
            ],
            info: { version: 1, author: "expo" },
          },
          null,
          2,
        ),
      );
      return cfg;
    },
  ]);
};
