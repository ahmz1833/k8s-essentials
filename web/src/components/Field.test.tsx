import { edit, read } from "@/lib/edit"
import type { Schema, Values } from "@/lib/schema"
import { cleanup, render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { useEffect, useState } from "react"
import { afterEach, expect, it } from "vitest"
import { Settings } from "./Field"

afterEach(cleanup)

const schema: Schema = {
  required: ["name"],
  properties: {
    name: { type: "string", title: "Name" },
    replicas: { type: "integer", title: "Replicas" },
    hosts: { type: "array", title: "Hosts", items: { type: "string" } },
    items: { type: "array", title: "Items", items: { type: "object", properties: { size: { type: "string", title: "Size" } } } },
    extra: { type: "object", title: "Extra" },
    people: { type: "array", title: "People", "x-ui-widget": "credentials" },
    internal: { type: "string" },
  },
}

let file = ""

function Form({ initial, defaults }: { initial: string; defaults: Values }) {
  const [text, setText] = useState(initial)
  useEffect(() => {
    file = text
  }, [text])
  return <Settings schema={schema} values={read(text).values} defaults={defaults} suggestions={{}} onChange={(path, value) => setText((current) => edit(current, path, value))} />
}

it("shows defaults without writing them to the file", async () => {
  render(<Form initial={"name: a\n"} defaults={{ replicas: 2 }} />)
  const replicas = screen.getByLabelText("Replicas")
  expect(replicas).toHaveProperty("placeholder", "2")
  expect(file).toBe("name: a\n")
  await userEvent.type(replicas, "5")
  expect(file).toBe("name: a\nreplicas: 5\n")
  await userEvent.click(screen.getByRole("button", { name: "Use the default for Replicas" }))
  expect(file).toBe("name: a\n")
})

it("offers no default for a required setting", () => {
  render(<Form initial={"name: a\n"} defaults={{}} />)
  expect(screen.queryByRole("button", { name: "Use the default for Name" })).toBeNull()
})

it("copies a default list before changing it, because Helm replaces lists", async () => {
  render(<Form initial="" defaults={{ hosts: ["a", "b"], items: [{ size: "1" }] }} />)
  await userEvent.type(screen.getByLabelText("Hosts 2"), "c")
  expect(read(file).values).toEqual({ hosts: ["a", "bc"] })
  await userEvent.type(screen.getByLabelText("Size"), "0")
  expect(read(file).values).toEqual({ hosts: ["a", "bc"], items: [{ size: "10" }] })
})

it("keeps invalid YAML out of the file", async () => {
  render(<Form initial="" defaults={{}} />)
  const extra = screen.getByLabelText("Extra")
  await userEvent.type(extra, "a: [[")
  await userEvent.tab()
  expect(file).toBe("")
  await userEvent.clear(extra)
  await userEvent.type(extra, "a: 1")
  await userEvent.tab()
  expect(read(file).values).toEqual({ extra: { a: 1 } })
})

it("hides internal settings and doesn't let forms edit credentials", () => {
  render(<Form initial="" defaults={{}} />)
  expect(screen.queryByText("internal")).toBeNull()
  expect(screen.getByText(/Managed on the Access page/)).toBeTruthy()
})
