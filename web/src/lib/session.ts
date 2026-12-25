const key = "token"

/** Takes the token from the link printed in the terminal, and reports whether there was one. */
export function signIn(): boolean {
  const token = /^#token=(.+)$/.exec(location.hash)?.[1]
  if (!token) return false
  localStorage.setItem(key, token)
  history.replaceState(null, "", "/")
  return true
}

export function authorization() {
  return { Authorization: `Bearer ${localStorage.getItem(key) ?? ""}` }
}
