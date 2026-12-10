// @nava/tokens switches modes on [data-nava-theme="dark"]; the console follows the operating system.
export function followSystemTheme(win: Pick<Window, "matchMedia" | "document"> = window): void {
  const query = win.matchMedia("(prefers-color-scheme: dark)")
  const apply = () => {
    if (query.matches) win.document.documentElement.setAttribute("data-nava-theme", "dark")
    else win.document.documentElement.removeAttribute("data-nava-theme")
  }
  apply()
  query.addEventListener("change", apply)
}
