import { Settings, type Suggestions } from "@/components/Field"
import { FileEditor } from "@/components/FileEditor"
import { Empty, Notice, PageHeader } from "@/components/Page"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { api } from "@/lib/api"
import { useCluster } from "@/lib/cluster"
import { merge } from "@/lib/schema"
import { useQuery } from "@tanstack/react-query"
import { cn } from "cn"
import { ChevronRight, Trash2 } from "lucide-react"
import { useState } from "react"
import { Link, useLocation } from "wouter"

type Props = { suggestions: Suggestions }

export function ClusterSettings({ suggestions }: Props) {
  const { setup, values, change } = useCluster()
  const contexts = useQuery({ queryKey: ["contexts"], queryFn: api.contexts })
  return (
    <FileEditor path="cluster.yaml" title="Cluster settings" description="How to reach the cluster, and what is the same for every tenant.">
      <div className="rounded-xl border bg-card p-5">
        <Settings
          schema={setup.clusterSchema}
          values={values("cluster.yaml")}
          defaults={{}}
          suggestions={{ ...suggestions, "kube-context": contexts.data ?? [] }}
          onChange={(path, value) => change("cluster.yaml", path, value)}
        />
      </div>
    </FileEditor>
  )
}

export function Platform({ suggestions }: Props) {
  const { setup, text, values, write, change } = useCluster()
  const { schema, defaults } = setup.charts.platform
  const file = "platform.yaml"
  if (text(file) === undefined) {
    return (
      <>
        <PageHeader title="Platform" description={schema.description} />
        <Empty>
          <p className="mb-4">This cluster has no platform yet. Tenants need one.</p>
          <Button onClick={() => write(file, "# Every setting has a default.\n")}>Add the platform</Button>
        </Empty>
      </>
    )
  }
  return (
    <FileEditor path={file} title="Platform" description={schema.description}>
      <ExtraFiles folder="" />
      <Settings schema={schema} values={values(file)} defaults={defaults} suggestions={suggestions} onChange={(path, value) => change(file, path, value)} />
    </FileEditor>
  )
}

function ExtraFiles({ folder }: { folder: string }) {
  const { cluster } = useCluster()
  const files = cluster.extras.filter((path) => path.startsWith(`${folder}dashboards/`) || path.startsWith(`${folder}rules/`))
  if (files.length === 0) return null
  return (
    <div className="mb-5 flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
      Also installed from files:
      {files.map((path) => (
        <Badge key={path} variant="secondary" className="font-mono font-normal">
          {path.slice(folder.length)}
        </Badge>
      ))}
    </div>
  )
}

const tenantNames = (paths: string[]) => paths.filter((path) => path.startsWith("tenants/")).map((path) => path.slice("tenants/".length, -".yaml".length))

export function Tenants() {
  const { cluster, unsaved, text, values, write } = useCluster()
  const [, navigate] = useLocation()
  const [name, setName] = useState("")
  const names = [...new Set(tenantNames([...cluster.files.map((file) => file.path), ...unsaved]))].sort()
  const taken = names.includes(name)
  return (
    <>
      <PageHeader title="Tenants" description="Teams that share this cluster, each with its own namespaces, access and limits.">
        <Button variant="outline" asChild>
          <Link href="/tenants/defaults">Shared defaults</Link>
        </Button>
      </PageHeader>
      {text("platform.yaml") === undefined && (
        <div className="mb-5">
          <Notice>
            Tenants need the platform, because it defines their roles. <Link href="/platform" className="underline">Add it first.</Link>
          </Notice>
        </div>
      )}
      {names.length === 0 && <Empty>No tenants yet.</Empty>}
      <ul className="grid gap-2">
        {names.map((tenant) => {
          const settings = values(`tenants/${tenant}.yaml`)
          const domains = Array.isArray(settings.domains) ? settings.domains.join(", ") : ""
          return (
            <li key={tenant}>
              <Link href={`/tenants/${tenant}`} className="flex items-center gap-4 rounded-xl border bg-card px-5 py-3.5 transition-colors hover:bg-accent">
                <span className="min-w-0 flex-1">
                  <span className="block font-medium">{tenant}</span>
                  <span className="block truncate text-sm text-muted-foreground">{domains || "No domains"}</span>
                </span>
                <ChevronRight className="size-4 text-muted-foreground" />
              </Link>
            </li>
          )
        })}
      </ul>
      <form
        className="mt-6 flex items-start gap-2"
        onSubmit={(event) => {
          event.preventDefault()
          write(`tenants/${name}.yaml`, `namespaces:\n  - name: ${name}\n`)
          navigate(`/tenants/${name}`)
        }}
      >
        <Input className="max-w-xs" required aria-label="Name of the new tenant" placeholder="team-name" pattern="[a-z0-9]([a-z0-9\-]*[a-z0-9])?" title="Lowercase letters, digits and dashes" value={name} onChange={(event) => setName(event.target.value)} />
        <Button type="submit" disabled={taken || name === "defaults"}>
          Add tenant
        </Button>
      </form>
    </>
  )
}

export function TenantDefaults({ suggestions }: Props) {
  const { setup, values, change } = useCluster()
  const { schema, defaults } = setup.charts.tenant
  const file = "tenant-defaults.yaml"
  // These differ for each tenant by nature.
  const { name: _, namespaces: _n, domains: _d, users: _u, pipelines: _p, ...properties } = schema.properties ?? {}
  return (
    <FileEditor path={file} title="Shared defaults" description="Settings for every tenant. A tenant's own file wins.">
      <Settings schema={{ ...schema, properties }} values={values(file)} defaults={defaults} suggestions={suggestions} onChange={(path, value) => change(file, path, value)} />
    </FileEditor>
  )
}

export function Tenant({ name, suggestions }: Props & { name: string }) {
  const { setup, text, values, change, remove } = useCluster()
  const [, navigate] = useLocation()
  const [asking, setAsking] = useState(false)
  const [problem, setProblem] = useState("")
  const file = `tenants/${name}.yaml`
  if (text(file) === undefined) return <Empty>There is no tenant called {name}.</Empty>
  const { schema, defaults } = setup.charts.tenant
  // The file name is the tenant's name.
  const { name: _, ...properties } = schema.properties ?? {}
  return (
    <FileEditor
      path={file}
      title={name}
      description={<Link href="/tenants" className="hover:underline">All tenants</Link>}
      actions={
        <Button variant="ghost" size="icon" aria-label={`Remove ${name}`} title="Remove" onClick={() => setAsking(!asking)}>
          <Trash2 />
        </Button>
      }
    >
      <div className={cn("grid gap-5", !asking && !problem && "hidden")}>
        <Notice title={`Remove ${name} from the settings?`}>
          <p>This deletes its file. What is installed stays in the cluster until you uninstall it with Helm.</p>
          {problem && <p className="text-destructive">{problem}</p>}
          <Button
            size="sm"
            variant="destructive"
            className="mt-2"
            onClick={() =>
              remove(file)
                .then(() => navigate("/tenants"))
                .catch((error: Error) => setProblem(error.message))
            }
          >
            Delete the file
          </Button>
        </Notice>
      </div>
      <div className="mt-5">
        <ExtraFiles folder={`tenants/${name}/`} />
        <Settings
          schema={{ ...schema, properties }}
          values={values(file)}
          defaults={merge(defaults, values("tenant-defaults.yaml"))}
          suggestions={suggestions}
          onChange={(path, value) => change(file, path, value)}
        />
      </div>
    </FileEditor>
  )
}
