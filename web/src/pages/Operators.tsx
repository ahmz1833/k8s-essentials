import { type Change, Settings, type Suggestions } from "@/components/Field"
import { FileEditor } from "@/components/FileEditor"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import type { Operator } from "@/lib/api"
import { useCluster } from "@/lib/cluster"
import type { Path } from "@/lib/edit"
import { isMap, type Value } from "@/lib/schema"
import { cn } from "cn"
import { ChevronDown, ExternalLink } from "lucide-react"
import { useState } from "react"

const file = "operators.yaml"

/** Turns tls-secrets into TLS & secrets. */
export function categoryTitle(category: string) {
  const words = category.split("-").map((word) => (word.length <= 3 ? word.toUpperCase() : word))
  const title = words.join(" & ")
  return title.charAt(0).toUpperCase() + title.slice(1)
}

export function Operators({ suggestions }: { suggestions: Suggestions }) {
  const { setup, values, change } = useCluster()
  const [search, setSearch] = useState("")
  const chosen = values(file)
  const isOn = (name: string, key: string) => isMap(chosen[name]) && chosen[name][key] === true
  const available = (name: string) => isOn(name, "enabled") || isOn(name, "external")
  const shown = setup.operators.filter((operator) => `${operator.title} ${operator.name} ${operator.description}`.toLowerCase().includes(search.toLowerCase()))
  const categories = [...new Set(shown.map((operator) => operator.category))].sort()
  return (
    <FileEditor path={file} title="Operators" description="Upstream charts, installed once per cluster. Switching one off doesn't uninstall it.">
      <Input type="search" className="mb-6 max-w-sm" placeholder="Search" aria-label="Search operators" value={search} onChange={(event) => setSearch(event.target.value)} />
      <div className="grid gap-8">
        {categories.map((category) => (
          <section key={category}>
            <h2 className="mb-2 text-sm font-medium text-muted-foreground">{categoryTitle(category)}</h2>
            <div className="divide-y rounded-xl border bg-card">
              {shown
                .filter((operator) => operator.category === category)
                .map((operator) => (
                  <OperatorRow
                    key={operator.name}
                    operator={operator}
                    own={isMap(chosen[operator.name]) ? (chosen[operator.name] as Record<string, Value>) : {}}
                    missing={isOn(operator.name, "enabled") ? (operator.requires ?? []).filter((name) => !available(name)) : []}
                    suggestions={suggestions}
                    onChange={(path, value) => change(file, path, value)}
                  />
                ))}
            </div>
          </section>
        ))}
      </div>
    </FileEditor>
  )
}

type RowProps = {
  operator: Operator
  own: Record<string, Value>
  missing: string[]
  suggestions: Suggestions
  onChange: Change
}

function OperatorRow({ operator, own, missing, suggestions, onChange }: RowProps) {
  const [open, setOpen] = useState(false)
  const { setup } = useCluster()
  const { version = {}, external = {} } = setup.operatorsSchema.additionalProperties.properties ?? {}
  const { name, chart } = operator
  const enabled = own.enabled === true
  const set = (path: Path, value: Value | undefined) => {
    // Every entry must say whether it is enabled.
    if (own.enabled === undefined) onChange([name, "enabled"], false)
    onChange([name, ...path], value)
  }
  return (
    <div className="px-5 py-4">
      <div className="flex items-center gap-4">
        <Switch aria-label={`Install ${operator.title}`} checked={enabled} onCheckedChange={(checked) => set(["enabled"], checked)} disabled={own.external === true} />
        <button type="button" className="min-w-0 flex-1 text-left" aria-expanded={open} onClick={() => setOpen(!open)}>
          <span className="flex flex-wrap items-center gap-2">
            <span className="font-medium">{operator.title}</span>
            <Badge variant="outline" className="font-mono text-[11px] font-normal text-muted-foreground">
              {String(own.version ?? chart.version)}
            </Badge>
            {own.external === true && <Badge variant="secondary">Installed by other means</Badge>}
          </span>
          <span className="block text-sm text-muted-foreground">{operator.description}</span>
        </button>
        <ChevronDown className={cn("size-4 shrink-0 text-muted-foreground transition-transform", open && "rotate-180")} aria-hidden />
      </div>
      {missing.map((needed) => (
        <p key={needed} className="mt-3 flex items-center gap-3 text-sm text-warning">
          Needs {needed}.
          <Button variant="outline" size="xs" onClick={() => onChange([needed, "enabled"], true)}>
            Switch it on
          </Button>
        </p>
      ))}
      {open && (
        <div className="mt-5 grid gap-5 border-t pt-5">
          {operator.requirements && (
            <ul className="list-disc space-y-1 pl-5 text-sm">
              {operator.requirements.map((requirement) => (
                <li key={requirement}>{requirement}</li>
              ))}
            </ul>
          )}
          <Settings
            path={["values"]}
            schema={operator.schema}
            values={isMap(own.values) ? own.values : {}}
            defaults={operator.values ?? {}}
            suggestions={suggestions}
            onChange={set}
          />
          <div className="grid gap-5 border-t pt-5">
            <Settings
              path={[]}
              schema={{ properties: { version, external } }}
              values={own}
              defaults={{ version: chart.version }}
              suggestions={{}}
              onChange={(path, value) => set(path, value === false ? undefined : value)}
            />
          </div>
          <p className="text-sm text-muted-foreground">
            Any other value of the {chart.name} chart can be set on the YAML tab.{" "}
            <a className="inline-flex items-center gap-1 text-primary hover:underline" href={operator.homepage} target="_blank" rel="noreferrer">
              Documentation <ExternalLink className="size-3" />
            </a>
          </p>
        </div>
      )}
    </div>
  )
}
