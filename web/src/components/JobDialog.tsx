import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { api, downloadKubeconfig, type Job } from "@/lib/api"
import { useCluster } from "@/lib/cluster"
import { cn } from "cn"
import { Download, LoaderCircle } from "lucide-react"
import { memo, useEffect, useEffectEvent, useRef, useState } from "react"
import { Notice } from "./Page"

const finished = (job: Job) => job.state !== "running" && job.state !== "confirm"

function useJob(initial: Job, onEnd: () => void) {
  const [job, setJob] = useState(initial)
  const [log, setLog] = useState("")
  const ended = useEffectEvent(onEnd)
  useEffect(() => {
    const stop = new AbortController()
    const follow = async () => {
      while (!stop.signal.aborted) {
        // A new connection starts from the beginning again.
        let received = ""
        const lost = api.follow(initial.id, stop.signal, (update) => {
          if (stop.signal.aborted) return
          received += update.log
          setJob(update.job)
          setLog(received)
          if (finished(update.job)) {
            stop.abort()
            ended()
          }
        })
        await lost.catch(() => undefined)
        await new Promise((resolve) => setTimeout(resolve, 1000))
      }
    }
    void follow()
    return () => stop.abort()
  }, [initial.id])
  return { job, log, setJob }
}

function heading(job: Job, confirmed: boolean) {
  switch (job.state) {
    case "confirm":
      return "Review the changes"
    case "done":
      return "Applied"
    case "failed":
      return "Failed"
    case "cancelled":
      return confirmed ? "Stopped" : "Nothing was changed"
    default:
      return confirmed ? "Applying" : "Comparing with the cluster"
  }
}

function explanation({ context, ...job }: Job) {
  if (job.state !== "confirm") return context && `Cluster context: ${context}`
  if (job.releases.length === 0) return `No release changes. Applying to ${context} still updates namespaces, Secrets and the default StorageClass.`
  return `Applying to ${context} changes: ${job.releases.join(", ")}.`
}

export function JobDialog({ initial, onClose }: { initial: Job; onClose: () => void }) {
  const { refresh } = useCluster()
  const { job, log, setJob } = useJob(initial, () => void refresh())
  const [confirmed, setConfirmed] = useState(false)
  const [problem, setProblem] = useState("")
  const attempt = (action: Promise<unknown>) => action.catch((error: Error) => setProblem(error.message))

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className={cn("flex max-h-[88dvh] flex-col sm:max-w-5xl", (log || !finished(job)) && "h-[88dvh]")} onInteractOutside={(event) => event.preventDefault()}>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            {job.state === "running" && <LoaderCircle className="size-4 animate-spin" />}
            {heading(job, confirmed)}
          </DialogTitle>
          <DialogDescription>{explanation(job)}</DialogDescription>
        </DialogHeader>
        {job.problem && <Notice tone="error">{job.problem}</Notice>}
        {problem && <Notice tone="error">{problem}</Notice>}
        {job.kubeconfigs.map((identity) => (
          <Kubeconfig key={identity} job={job} identity={identity} onDone={() => setJob({ ...job, kubeconfigs: job.kubeconfigs.filter((other) => other !== identity) })} />
        ))}
        {(log || !finished(job)) && <Log text={log} follow={confirmed} />}
        <DialogFooter>
          {job.state === "running" && (
            <Button variant="outline" onClick={() => attempt(api.cancel(job.id))}>
              Stop
            </Button>
          )}
          {job.state === "confirm" && (
            <>
              <Button variant="outline" onClick={() => attempt(api.answer(job.id, false))}>
                Cancel
              </Button>
              <Button
                onClick={() => {
                  setConfirmed(true)
                  void attempt(api.answer(job.id, true))
                }}
              >
                Apply
              </Button>
            </>
          )}
          {finished(job) && <Button onClick={onClose}>Close</Button>}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function Kubeconfig({ job, identity, onDone }: { job: Job; identity: string; onDone: () => void }) {
  const [problem, setProblem] = useState("")
  return (
    <Notice title={`Kubeconfig for ${identity}`}>
      <p>It can be downloaded once. Send it over a private channel, then delete it.</p>
      {problem && <p className="text-destructive">{problem}</p>}
      <Button
        size="sm"
        className="mt-2"
        onClick={() =>
          downloadKubeconfig(`jobs/${job.id}/kubeconfig`, { identity }, identity)
            .then(onDone)
            .catch((error: Error) => setProblem(error.message))
        }
      >
        <Download /> Download
      </Button>
    </Notice>
  )
}

const Log = memo(function Log({ text, follow }: { text: string; follow: boolean }) {
  const end = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (follow) end.current?.scrollIntoView({ block: "end" })
  }, [text, follow])
  return (
    <div className="min-h-0 flex-1 overflow-auto rounded-lg border bg-muted/50 p-4 font-mono text-xs leading-5" tabIndex={0} aria-label="Output">
      {text.split("\n").map((line, index) => (
        <div
          key={index}
          className={cn(
            "min-h-5 whitespace-pre",
            line.startsWith("+") && "bg-success/10 text-success",
            line.startsWith("-") && "bg-destructive/10 text-destructive",
            line.startsWith("$ ") && "mt-3 text-muted-foreground",
            /^(Note|Warning):/.test(line) && "whitespace-pre-wrap text-warning",
          )}
        >
          {line}
        </div>
      ))}
      <div ref={end} />
    </div>
  )
})
