import { describe, expect, it } from "vitest"
import { edit, read } from "./edit"

const file = `# Shared by everyone
certificates: {enabled: true} # needs cert-manager
metrics:
  # Kept twice
  replicationFactor: 2
  storage: {size: 20Gi}
hosts:
  - a.example.com
`

describe("edit", () => {
  it("changes one line and nothing else", () => {
    expect(edit(file, ["metrics", "replicationFactor"], 3)).toBe(file.replace("Factor: 2", "Factor: 3"))
    expect(edit(file, ["certificates", "enabled"], false)).toBe(file.replace("{enabled: true}", "{enabled: false}"))
    expect(edit(file, ["hosts", 0], "b.example.com")).toBe(file.replace("a.example.com", "b.example.com"))
  })

  it("keeps the comments of what it changes", () => {
    expect(edit("a: 1 # why\n", ["a"], 2)).toBe("a: 2 # why\n")
    expect(edit("a:\n  - x # one\n  - z # two\n", ["a"], ["x", "z", "new"])).toBe("a:\n  - x # one\n  - z # two\n  - new\n")
    expect(edit("a:\n  - x # one\n  - z # two\n", ["a"], ["z"])).toBe("a:\n  - z # two\n")
    expect(edit("a:\n  b: 1 # why\n  c: 2\n", ["a"], { b: 3 })).toBe("a:\n  b: 3 # why\n")
  })

  it("copes with aliases", () => {
    const shared = "a: &size 1Gi # why\nb: *size\n"
    expect(edit(shared, ["b"], "2Gi")).toBe("a: &size 1Gi # why\nb: 2Gi\n")
    expect(read(edit(shared, ["a"], undefined)).values).toEqual({ b: "1Gi" })
    expect(read(edit("a: &x {c: 1}\nb: *x\n", ["b", "c"], 2)).values).toEqual({ a: { c: 1 }, b: { c: 2 } })
  })

  it("keeps the file's own indentation", () => {
    for (const own of ["a:\n    b: 1\n    c: 3\n", "a:\n  b: 1\nlist:\n- x\n"]) {
      expect(edit(own, ["a", "b"], 2)).toBe(own.replace("1", "2"))
    }
  })

  it("creates what is missing", () => {
    expect(edit("", ["a", "b"], "c")).toBe("a:\n  b: c\n")
    expect(edit("a:\n", ["a", "b"], "c")).toBe("a:\n  b: c\n")
    expect(edit("{}\n", ["a"], 1)).toContain("a: 1")
    expect(edit("# Only a note\n", ["a"], 1)).toBe("# Only a note\n\na: 1\n")
  })

  it("removes parents that end up empty", () => {
    expect(edit("a: {b: {c: 1}}\nd: 2\n", ["a", "b", "c"], undefined)).toBe("d: 2\n")
    expect(edit("a: 1\n", ["a"], undefined)).toBe("")
  })

  it("quotes text that YAML would read as something else", () => {
    expect(read(edit("", ["cpu"], "2")).values).toEqual({ cpu: "2" })
    expect(read(edit("", ["name"], "yes: no")).values).toEqual({ name: "yes: no" })
  })
})

describe("read", () => {
  it("explains files that can't be shown as a form", () => {
    expect(read("a: [").error).toBeTruthy()
    expect(read("- a").error).toBeTruthy()
    expect(read("")).toEqual({ values: {} })
  })
})
