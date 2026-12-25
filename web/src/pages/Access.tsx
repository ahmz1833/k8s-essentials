import { Empty, Loading, Notice, PageHeader } from "@/components/Page"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { type AccessChange, type AccessEntry, api, downloadKubeconfig } from "@/lib/api"
import { useCluster } from "@/lib/cluster"
import { daysUntil } from "@/lib/format"
import type { Schema } from "@/lib/schema"
import { useMutation, useQuery } from "@tanstack/react-query"
import { Download, Plus } from "lucide-react"
import { type ReactNode, useState } from "react"

type Question = { kind: "add" } | { kind: "rotate" | "revoke"; entry: AccessEntry }

export function Access() {
  const { cluster, unsaved } = useCluster()
  const { data, error } = useQuery({
    queryKey: ["live", cluster.name, "access"],
    queryFn: () => api.access(cluster.name),
    enabled: cluster.problem === "",
  })
  const [question, setQuestion] = useState<Question>()
  const [problem, setProblem] = useState("")
  const tenants = cluster.files.filter((file) => file.path.startsWith("tenants/")).map((file) => file.path.slice(8, -5))
  const blocked = unsaved.length > 0 || cluster.problem !== "" || tenants.length === 0
  return (
    <>
      <PageHeader title="Access" description="Who can use each tenant. Every person and pipeline has a kubeconfig of its own.">
        <Button disabled={blocked} onClick={() => setQuestion({ kind: "add" })}>
          <Plus /> Give access
        </Button>
      </PageHeader>
      <div className="grid gap-4">
        {unsaved.length > 0 && <Notice>Save or discard your other changes first.</Notice>}
        {(error || problem) && <Notice tone="error">{problem || error?.message}</Notice>}
        {tenants.length === 0 && <Empty>Add a tenant first.</Empty>}
        {!data && !error && cluster.problem === "" && <Loading>Asking the cluster…</Loading>}
        {data && tenants.length > 0 && data.length === 0 && <Empty>Nobody has access yet.</Empty>}
        {data && data.length > 0 && (
          <div className="overflow-hidden rounded-xl border bg-card">
            <Table>
              <TableHeader>
                <TableRow>
                  {["Tenant", "Identity", "Role", "Validity", ""].map((column) => (
                    <TableHead key={column} className="px-4">
                      {column}
                    </TableHead>
                  ))}
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.map((entry) => (
                  <TableRow key={`${entry.tenant}/${entry.identity}`}>
                    <TableCell className="px-4">{entry.tenant}</TableCell>
                    <TableCell className="px-4 font-mono text-xs">{entry.identity}</TableCell>
                    <TableCell className="px-4">
                      <Badge variant="secondary">{entry.role}</Badge>
                    </TableCell>
                    <TableCell className="px-4">{validity(entry)}</TableCell>
                    <TableCell className="px-4 text-right">
                      {entry.role === "pipeline" && entry.created && (
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          title="Download the kubeconfig"
                          aria-label={`Download the kubeconfig of ${entry.identity}`}
                          onClick={() =>
                            downloadKubeconfig(`clusters/${cluster.name}/kubeconfig`, { tenant: entry.tenant, pipeline: entry.identity }, `${entry.tenant}-${entry.identity}`).then(
                              () => setProblem(""),
                              (failure: Error) => setProblem(failure.message),
                            )
                          }
                        >
                          <Download />
                        </Button>
                      )}
                      <Button variant="ghost" size="sm" disabled={blocked} onClick={() => setQuestion({ kind: "rotate", entry })}>
                        Rotate
                      </Button>
                      <Button variant="ghost" size="sm" className="text-destructive" disabled={blocked} onClick={() => setQuestion({ kind: "revoke", entry })}>
                        Revoke
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </div>
      {question?.kind === "add" && <Give tenants={tenants} onClose={() => setQuestion(undefined)} />}
      {question && question.kind !== "add" && <Replace question={question} onClose={() => setQuestion(undefined)} />}
    </>
  )
}

function validity(entry: AccessEntry) {
  if (entry.role === "pipeline") return entry.created ? `No expiry, ${-daysUntil(entry.created) - 1} days old` : "Not applied yet"
  if (!entry.expires) return "Unknown"
  const days = daysUntil(entry.expires)
  return days < 0 ? <span className="text-destructive">Expired {entry.expires}</span> : `${days} days left`
}

function Question({ title, description, action, change, onClose, children }: { title: string; description: string; action: string; change: AccessChange; onClose: () => void; children?: ReactNode }) {
  const { cluster, run } = useCluster()
  const start = useMutation({ mutationFn: () => run(() => api.changeAccess(cluster.name, change)), onSuccess: onClose })
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <form
          className="grid gap-5"
          onSubmit={(event) => {
            event.preventDefault()
            start.mutate()
          }}
        >
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>
          {children}
          {start.error && <Notice tone="error">{start.error.message}</Notice>}
          <DialogFooter>
            <Button type="submit" disabled={start.isPending}>
              {action}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/** The roles come from the tenant chart, so a new one appears here by itself. */
function useRoles() {
  const { setup } = useCluster()
  const users = setup.charts.tenant.schema.properties?.users as Schema | undefined
  return (users?.items?.properties?.role?.enum ?? []).map(String)
}

function Give({ tenants, onClose }: { tenants: string[]; onClose: () => void }) {
  const roles = [...useRoles(), "pipeline"]
  const [tenant, setTenant] = useState(tenants[0] ?? "")
  const [role, setRole] = useState(roles[0] ?? "")
  const [name, setName] = useState("")
  const forPipeline = role === "pipeline"
  return (
    <Question
      title="Give access"
      description="You review the change before anything is issued."
      action="Review"
      change={forPipeline ? { action: "add-pipeline", tenant, name } : { action: "add-user", tenant, name, role }}
      onClose={onClose}
    >
      <Choice label="Tenant" value={tenant} options={tenants} onChange={setTenant} />
      <Choice label="Role" value={role} options={roles} onChange={setRole} />
      <div className="grid gap-2">
        <Label htmlFor="identity">{forPipeline ? "Pipeline name" : "Email"}</Label>
        <Input id="identity" key={role} required type={forPipeline ? "text" : "email"} placeholder={forPipeline ? "gitlab" : "alice@example.com"} pattern={forPipeline ? "[a-z0-9]([a-z0-9\\-]*[a-z0-9])?" : undefined} value={name} onChange={(event) => setName(event.target.value)} />
      </div>
    </Question>
  )
}

function Choice({ label, value, options, onChange }: { label: string; value: string; options: string[]; onChange: (value: string) => void }) {
  return (
    <div className="grid gap-2">
      <Label htmlFor={label}>{label}</Label>
      <Select value={value} onValueChange={onChange}>
        <SelectTrigger id={label} className="w-full">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {options.map((option) => (
            <SelectItem key={option} value={option}>
              {option}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

function Replace({ question: { kind, entry }, onClose }: { question: Extract<Question, { entry: AccessEntry }>; onClose: () => void }) {
  const [keepOld, setKeepOld] = useState(false)
  const rotating = kind === "rotate"
  return (
    <Question
      title={`${rotating ? "Rotate" : "Revoke"} ${entry.identity}`}
      description={rotating ? "Creates a new kubeconfig. You review the change first." : "Ends access as soon as the change is applied. You review it first."}
      action="Review"
      change={{ action: kind, tenant: entry.tenant, name: entry.identity, keepOld: rotating && keepOld }}
      onClose={onClose}
    >
      {rotating && (
        <div className="flex items-center justify-between gap-4">
          <Label htmlFor="keep">Keep the old one working until you revoke it</Label>
          <Switch id="keep" checked={keepOld} onCheckedChange={setKeepOld} />
        </div>
      )}
    </Question>
  )
}
