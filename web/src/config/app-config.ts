import packageJson from "../../package.json";

// The tagline is the product phrase and stays in English in every locale.
const TAGLINE = "AegisStrike orchestrates offensive security engines";

export const APP_CONFIG = {
  name: "AegisStrike Platform",
  shortName: "AegisStrike",
  tagline: TAGLINE,
  version: packageJson.version,
  meta: {
    title: "AegisStrike Platform",
    description: TAGLINE,
  },
};
