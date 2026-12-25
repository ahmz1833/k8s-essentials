import { useEffect, useState } from "react"

/** Follows the system until the button is used. */
export function useTheme() {
  const [dark, setDark] = useState(() => {
    const chosen = localStorage.getItem("theme")
    return chosen ? chosen === "dark" : matchMedia("(prefers-color-scheme: dark)").matches
  })
  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark)
  }, [dark])
  const toggle = () => {
    localStorage.setItem("theme", dark ? "light" : "dark")
    setDark(!dark)
  }
  return { dark, toggle }
}
