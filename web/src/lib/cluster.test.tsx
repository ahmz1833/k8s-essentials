import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { act, cleanup, render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { useState } from "react"
import { afterEach, expect, it, vi } from "vitest"
import { api, type Cluster, type Setup } from "./api"
import { ClusterProvider, useCluster, useDrafts } from "./cluster"

afterEach(cleanup)

function Editor() {
  const { text, write, save, unsaved } = useCluster()
  return (
    <>
      <textarea value={text("cluster.yaml")} onChange={(event) => write("cluster.yaml", event.target.value)} />
      <button onClick={() => void save()}>Save</button>
      <p>Unsaved: {unsaved.length}</p>
    </>
  )
}

function Pages() {
  const drafts = useDrafts()
  const [open, setOpen] = useState(true)
  return (
    <>
      <button onClick={() => setOpen(!open)}>Toggle</button>
      {open && (
        <ClusterProvider setup={{} as Setup} name="test" drafts={drafts} fallback={() => null}>
          <Editor />
        </ClusterProvider>
      )}
    </>
  )
}

it("keeps what is typed while saving or on another page", async () => {
  const onDisk = { path: "cluster.yaml", content: "a: 1", version: "1" }
  vi.spyOn(api, "cluster").mockImplementation(() => Promise.resolve({ name: "test", files: [{ ...onDisk }], extras: [], problem: "", job: null } satisfies Cluster))
  let answer = () => {}
  const save = vi.spyOn(api, "save").mockImplementation((_, file) => {
    onDisk.content = file.content
    onDisk.version += "+"
    const version = onDisk.version
    return new Promise((resolve) => (answer = () => resolve({ version, problem: "" })))
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Pages />
    </QueryClientProvider>,
  )
  const user = userEvent.setup()
  const value = () => screen.getByRole<HTMLTextAreaElement>("textbox").value

  await user.type(await screen.findByRole("textbox"), "2")
  await user.click(screen.getByText("Toggle"))
  await user.click(screen.getByText("Toggle"))
  expect(value()).toBe("a: 12")

  await user.click(screen.getByText("Save"))
  await user.type(screen.getByRole("textbox"), "3")
  await act(async () => answer())
  expect(value()).toBe("a: 123")
  await user.click(screen.getByText("Save"))
  expect(save.mock.lastCall?.[1]).toMatchObject({ content: "a: 123", version: "1+" })
  await act(async () => answer())
  expect(await screen.findByText("Unsaved: 0")).toBeTruthy()
})
