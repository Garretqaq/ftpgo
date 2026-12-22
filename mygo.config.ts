import { defineConfig } from "mygo-cli";

// The release tag is the single version input: scripts/apply_version.sh writes
// the same value into the Go sources and exports FTPGO_VERSION for this config,
// so the bundle metadata and the About panel never drift apart.
const version = process.env.FTPGO_VERSION ?? "0.0.0-dev";
const notarizeProfile = process.env.MYGO_NOTARIZE_PROFILE;
const notarizeKeychain = process.env.MYGO_NOTARIZE_KEYCHAIN;

export default defineConfig({
  name: "FtpGo",
  identifier: "run.mygo.ftpgo",
  version,
  // `mygo dev` runs devCommand and loads devUrl; `mygo build` runs
  // buildCommand and embeds frontendDist into the app.
  devUrl: "http://localhost:5173",
  devCommand: "bun run dev:web",
  buildCommand: "bun run build:web",
  frontendDist: "dist",
  bindings: "src/mygo.ts",
  out: "build",
  ...(notarizeProfile
    ? {
        macos: {
          notarize: {
            keychainProfile: notarizeProfile,
            ...(notarizeKeychain ? { keychain: notarizeKeychain } : {}),
          },
        },
      }
    : {}),
});
