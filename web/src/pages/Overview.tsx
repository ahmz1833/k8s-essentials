import { Empty, Loading, Notice, PageHeader } from "@/components/Page"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { api, type Status } from "@/lib/api"
import { useCluster } from "@/lib/cluster"
import { daysUntil, usedShare } from "@/lib/format"
import { useQuery } from "@tanstack/react-query"
import { cn } from "cn"
import { RefreshCw } from "lucide-react"
import type { ReactNode } from "react"

const soon = 21

export function Overview() {
  const { cluster, values } = useCluster()
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: ["live", cluster.name, "status"],
    queryFn: () => api.status(cluster.name),
    refetchInterval: 30_000,
    enabled: cluster.problem === "",
  })
  return (
    <>
      <PageHeader title="Overview" description={`Context ${String(values("cluster.yaml").context ?? "not set")}${data ? `, Kubernetes ${data.kubernetesVersion}` : ""}`}>
        <Button variant="outline" size="icon" aria-label="Refresh" title="Refresh" onClick={() => void refetch()} disabled={isFetching}>
          <RefreshCw className={cn(isFetching && "animate-spin")} />
        </Button>
      </PageHeader>
      {cluster.problem !== "" && <Empty>The live state appears here once the settings are complete.</Empty>}
      {error && (
        <Notice tone="error" title="The cluster can't be reached">
          {error.message}
        </Notice>
      )}
      {!data && !error && cluster.problem === "" && <Loading>Asking the cluster…</Loading>}
      {data && !error && <Report status={data} />}
    </>
  )
}

function Report({ status }: { status: Status }) {
  const { values } = useCluster()
  const failed = status.releases.filter((release) => release.status !== "deployed" || (release.wanted && release.wanted !== release.version))
  const ready = status.nodes.filter((node) => node.ready).length
  const expiring = status.certificates.filter((certificate) => !certificate.ready || daysUntil(certificate.expires) < soon)
  const wanted = String(values("cluster.yaml").defaultStorageClass ?? "")
  return (
    <div className="grid gap-8">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile label="Nodes ready" value={`${ready}/${status.nodes.length}`} bad={ready < status.nodes.length} />
        <Tile label="Releases to look at" value={failed.length} bad={failed.length > 0} />
        <Tile label="Failing pods" value={status.pods.length} bad={status.pods.length > 0} />
        <Tile label="Certificates to look at" value={expiring.length} bad={expiring.length > 0} />
      </div>
      <Warnings status={status} wantedClass={wanted} />
      <Part title="Failing pods" columns={["Namespace", "Pod", "Reason", "Restarts"]} rows={status.pods} empty="Every pod works.">
        {(pod) => [pod.namespace, pod.name, <State key="state" bad>{pod.reason}</State>, pod.restarts]}
      </Part>
      <Part title="Releases" columns={["Name", "Namespace", "State", "Version"]} rows={status.releases} empty="Nothing is installed yet.">
        {(release) => [release.name, release.namespace, <ReleaseState key="state" release={release} />, release.wanted && release.version && release.wanted !== release.version ? `${release.version} → ${release.wanted}` : release.version || release.wanted]}
      </Part>
      <Part title="Nodes" columns={["Name", "State", "Version"]} rows={status.nodes} empty="No nodes.">
        {(node) => [node.name, <State key="state" bad={!node.ready} warn={node.warnings.length > 0}>{[node.ready ? "Ready" : "Not ready", ...node.warnings].join(", ")}</State>, node.version]}
      </Part>
      {status.quotas.length > 0 && <Quotas quotas={status.quotas} />}
      {status.certificates.length > 0 && (
        <Part title="Certificates" columns={["Namespace", "Name", "State"]} rows={status.certificates} empty="">
          {(certificate) => {
            const days = daysUntil(certificate.expires)
            const text = certificate.expires ? (days < 0 ? "Expired" : `${days} days left`) : "Not issued"
            return [certificate.namespace, certificate.name, <State key="state" bad={!certificate.ready || days < 0} warn={days < soon}>{text}</State>]
          }}
        </Part>
      )}
      {status.databases.length > 0 && (
        <Part title="Databases" columns={["Namespace", "Name", "Instances", "Backups"]} rows={status.databases} empty="">
          {(database) => [
            database.namespace,
            database.name,
            <State key="state" bad={database.ready < database.instances}>{`${database.ready}/${database.instances} ready`}</State>,
            <State key="backup" bad={database.backupFailed} warn={!database.backup && !database.replica}>{backupState(database)}</State>,
          ]}
        </Part>
      )}
    </div>
  )
}

function backupState(database: Status["databases"][number]) {
  if (database.backupFailed) return "Failing"
  if (database.replica) return "Copy of another"
  return database.backup ? "Scheduled" : "None"
}

function Warnings({ status, wantedClass }: { status: Status; wantedClass: string }) {
  const classes = status.defaultStorageClasses
  return (
    <div className="grid gap-2 empty:hidden">
      {status.problems.map((problem) => (
        <Notice key={problem} title="A part could not be read">
          {problem}
        </Notice>
      ))}
      {classes.length > 1 && <Notice>There are {classes.length} default StorageClasses: {classes.join(", ")}. Applying again leaves only the one in the cluster settings.</Notice>}
      {classes.length === 0 && wantedClass === "" && <Notice>There is no default StorageClass, so volumes that name none stay pending.</Notice>}
    </div>
  )
}

function ReleaseState({ release }: { release: Status["releases"][number] }) {
  if (!release.status) return <State warn>Not installed</State>
  if (release.status !== "deployed") return <State bad>{release.status}</State>
  if (release.wanted && release.wanted !== release.version) return <State warn>Other version installed</State>
  return <State>Deployed</State>
}

function State({ bad, warn, children }: { bad?: boolean; warn?: boolean; children: ReactNode }) {
  const color = bad ? "bg-destructive" : warn ? "bg-warning" : "bg-success"
  return (
    <span className="inline-flex items-center gap-2">
      <span className={cn("size-2 shrink-0 rounded-full", color)} aria-hidden />
      {children}
    </span>
  )
}

function Tile({ label, value, bad }: { label: string; value: ReactNode; bad: boolean }) {
  return (
    <div className="rounded-xl border bg-card p-4">
      <p className="text-sm text-muted-foreground">{label}</p>
      <p className={cn("mt-1 text-2xl font-semibold tabular-nums", bad && "text-destructive")}>{value}</p>
    </div>
  )
}

function Part<T>({ title, columns, rows, empty, children }: { title: string; columns: string[]; rows: T[]; empty: string; children: (row: T) => ReactNode[] }) {
  return (
    <section>
      <h2 className="mb-2 font-medium">{title}</h2>
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{empty}</p>
      ) : (
        <div className="overflow-hidden rounded-xl border bg-card">
          <Table>
            <TableHeader>
              <TableRow>
                {columns.map((column) => (
                  <TableHead key={column} className="px-4">
                    {column}
                  </TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row, index) => (
                <TableRow key={index}>
                  {children(row).map((cell, column) => (
                    <TableCell key={column} className="px-4">
                      {cell}
                    </TableCell>
                  ))}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </section>
  )
}

function Quotas({ quotas }: { quotas: Status["quotas"] }) {
  return (
    <section>
      <h2 className="mb-2 font-medium">Quota use</h2>
      <div className="grid gap-3 md:grid-cols-2">
        {quotas.map((quota) => (
          <div key={quota.namespace} className="rounded-xl border bg-card p-4">
            <h3 className="mb-3 text-sm font-medium">{quota.namespace}</h3>
            <div className="grid gap-3">
              {Object.entries(quota.hard ?? {})
                .filter(([, hard]) => hard !== "0")
                .map(([resource, hard]) => (
                  <Meter key={resource} label={resource} used={quota.used?.[resource] ?? "0"} hard={hard} />
                ))}
            </div>
          </div>
        ))}
      </div>
    </section>
  )
}

function Meter({ label, used, hard }: { label: string; used: string; hard: string }) {
  const share = usedShare(used, hard)
  return (
    <div>
      <div className="mb-1 flex justify-between gap-3 text-xs">
        <span className="truncate text-muted-foreground" title={label}>
          {label}
        </span>
        <span className="shrink-0 tabular-nums">
          {used} of {hard}
        </span>
      </div>
      <div className="h-1.5 overflow-hidden rounded-full bg-muted" role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(share * 100)}>
        <div className={cn("h-full rounded-full", share >= 0.9 ? "bg-destructive" : share >= 0.75 ? "bg-warning" : "bg-primary")} style={{ width: `${Math.min(100, share * 100)}%` }} />
      </div>
    </div>
  )
}

