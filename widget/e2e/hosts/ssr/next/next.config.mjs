import { fileURLToPath } from "node:url";
const v2 = fileURLToPath(new URL("../../../../dist/v2.js", import.meta.url)); // the built v2 module; its @nava/sdk resolves from the repo's node_modules
export default {
  reactStrictMode: true,
  typescript: { ignoreBuildErrors: true },
  eslint: { ignoreDuringBuilds: true },
  outputFileTracingRoot: fileURLToPath(new URL("../../../../..", import.meta.url)),
  webpack(config) {
    config.resolve.alias["@nava/records-widget/v2"] = v2;
    return config;
  },
};
