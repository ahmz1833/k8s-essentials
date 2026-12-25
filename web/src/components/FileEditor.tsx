import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { useCluster } from "@/lib/cluster"
import { read } from "@/lib/edit"
import { lazy, type ReactNode, Suspense } from "react"
import { Loading, Notice, PageHeader } from "./Page"

const YamlEditor = lazy(() => import("./YamlEditor"))

type Props = {
  path: string
  title: string
  description?: ReactNode
  actions?: ReactNode
  /** The form. The YAML tab always edits the same text. */
  children: ReactNode
}

export function FileEditor({ path, title, description, actions, children }: Props) {
  const { text, write } = useCluster()
  const content = text(path) ?? ""
  const { error } = read(content)
  return (
    <Tabs defaultValue="form">
      <PageHeader title={title} description={description}>
        {actions}
        <TabsList>
          <TabsTrigger value="form">Form</TabsTrigger>
          <TabsTrigger value="yaml">YAML</TabsTrigger>
        </TabsList>
      </PageHeader>
      <TabsContent value="form">
        {error ? (
          <Notice tone="error" title="The form can't show this file. Fix it on the YAML tab.">
            {error}
          </Notice>
        ) : (
          children
        )}
      </TabsContent>
      <TabsContent value="yaml">
        <Suspense fallback={<Loading>Loading the editor…</Loading>}>
          <YamlEditor label={path} value={content} onChange={(changed) => write(path, changed)} dark={document.documentElement.classList.contains("dark")} />
        </Suspense>
      </TabsContent>
    </Tabs>
  )
}
