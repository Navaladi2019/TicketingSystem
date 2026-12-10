// CI-C15: colour literals live in ui/tokens.css only.
const message = "Use a --nava-* token; colour literals belong in ui/tokens.css."

export default {
  ignoreFiles: ["**/dist/**", "**/dist-canary/**", "**/dist-drafts/**", "**/node_modules/**", "**/playwright-report/**", "ui/tokens.css"],
  rules: {
    "color-no-hex": [true, { message }],
    "color-named": ["never", { message }],
    "function-disallowed-list": [["rgb", "rgba", "hsl", "hsla", "hwb", "lab", "lch", "oklab", "oklch", "color"], { message }],
  },
}
