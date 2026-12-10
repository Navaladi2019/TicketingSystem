// CI-C15: colour literals live in @nava/tokens (tokens/src/nava.tokens.json) only.
const message = "Use a --nava-* token; colour literals belong in @nava/tokens (tokens/src/nava.tokens.json)."

export default {
  ignoreFiles: ["**/dist/**", "**/dist-canary/**", "**/dist-drafts/**", "**/node_modules/**", "**/playwright-report/**", "tokens/**"],
  rules: {
    "color-no-hex": [true, { message }],
    "color-named": ["never", { message }],
    "function-disallowed-list": [["rgb", "rgba", "hsl", "hsla", "hwb", "lab", "lch", "oklab", "oklch", "color"], { message }],
  },
}
