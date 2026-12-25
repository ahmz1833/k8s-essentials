import { cn } from "cn"
import { CircleAlert, LoaderCircle } from "lucide-react"
import type { ReactNode } from "react"

export function PageHeader({ title, description, children }: { title: string; description?: ReactNode; children?: ReactNode }) {
  return (
    <header className="mb-6 flex flex-wrap items-start justify-between gap-4">
      <div>
        <h1 className="text-xl font-semibold">{title}</h1>
        {description && <p className="mt-1 max-w-2xl text-sm text-muted-foreground">{description}</p>}
      </div>
      {children && <div className="flex items-center gap-2">{children}</div>}
    </header>
  )
}

export function Notice({ tone = "warning", title, children }: { tone?: "warning" | "error"; title?: string; children: ReactNode }) {
  return (
    <div
      role={tone === "error" ? "alert" : undefined}
      className={cn(
        "flex gap-3 rounded-lg border p-3 text-sm",
        tone === "error" ? "border-destructive/40 bg-destructive/5" : "border-warning/40 bg-warning/5",
      )}
    >
      <CircleAlert className={cn("mt-0.5 size-4 shrink-0", tone === "error" ? "text-destructive" : "text-warning")} />
      <div className="min-w-0">
        {title && <p className="font-medium">{title}</p>}
        <div className="break-words whitespace-pre-wrap">{children}</div>
      </div>
    </div>
  )
}

export function Loading({ children = "Loading…" }: { children?: ReactNode }) {
  return (
    <p className="flex items-center gap-2 text-sm text-muted-foreground">
      <LoaderCircle className="size-4 animate-spin" /> {children}
    </p>
  )
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="rounded-xl border border-dashed p-8 text-center text-sm text-muted-foreground">{children}</div>
}
