import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { fromYaml, type Path, toYaml } from "@/lib/edit"
import { isMap, kindOf, type Schema, type Value, type Values } from "@/lib/schema"
import { cn } from "cn"
import { Plus, RotateCcw, Trash2 } from "lucide-react"
import { type ReactNode, useId, useState } from "react"

export type Change = (path: Path, value: Value | undefined) => void
export type Suggestions = Record<string, string[]>

type FieldProps = {
  name: string
  schema: Schema
  path: Path
  /** What the file sets, or undefined if it leaves the default. */
  value: Value | undefined
  fallback: Value | undefined
  required?: boolean
  onChange: Change
  suggestions: Suggestions
}

type SettingsProps = {
  schema: Schema
  path?: Path
  values: Values
  defaults: Values
  onChange: Change
  suggestions: Suggestions
}

const notes: Record<string, string> = {
  credentials: "Managed on the Access page, because each entry needs a kubeconfig.",
}

/** Shows the settings a schema describes. Groups become sections. */
export function Settings({ schema, path = [], values, defaults, onChange, suggestions }: SettingsProps) {
  const fields = Object.entries(schema.properties ?? {}).filter(([, field]) => field.title)
  return (
    <div className="grid gap-5">
      {fields.map(([name, field]) => (
        <Field
          key={name}
          name={name}
          schema={field}
          path={[...path, name]}
          value={values[name]}
          fallback={defaults[name] ?? field.default}
          required={schema.required?.includes(name)}
          onChange={onChange}
          suggestions={suggestions}
        />
      ))}
    </div>
  )
}

export function Field(props: FieldProps) {
  const { schema, path, value, fallback, onChange, suggestions } = props
  const kind = kindOf(schema)
  const widget = schema["x-ui-widget"] ?? ""
  if (widget === "files" || notes[widget]) {
    return <Row {...props} note={notes[widget]} />
  }
  if (kind === "group") {
    return (
      <Section title={schema.title ?? props.name} description={schema.description} nested={path.length > 1}>
        <Settings
          schema={schema}
          path={path}
          values={isMap(value) ? value : {}}
          defaults={isMap(fallback) ? fallback : {}}
          onChange={onChange}
          suggestions={suggestions}
        />
      </Section>
    )
  }
  const inputs = { switch: SwitchInput, choice: ChoiceInput, text: TextInput, number: NumberInput, texts: TextsInput, items: ItemsInput, yaml: YamlInput }
  const Control = inputs[kind]
  const wide = kind === "yaml" || kind === "items" || kind === "texts"
  return <Row {...props} wide={wide} control={(id) => <Control {...props} id={id} />} />
}

export function Section({ title, description, nested, children }: { title: string; description?: string; nested?: boolean; children: ReactNode }) {
  return (
    <section className={cn(nested ? "border-l-2 pl-4" : "rounded-xl border bg-card p-5")}>
      <h3 className={cn("font-medium", nested ? "text-sm" : "text-base")}>{title}</h3>
      {description && <p className="mt-0.5 text-sm text-muted-foreground">{description}</p>}
      <div className="mt-4">{children}</div>
    </section>
  )
}

function Row({ name, schema, path, value, required, onChange, control, note, wide }: FieldProps & { control?: (id: string) => ReactNode; note?: string; wide?: boolean }) {
  const id = useId()
  return (
    <div className={cn("grid items-start gap-x-6 gap-y-2", !wide && "sm:grid-cols-[minmax(0,1fr)_minmax(0,18rem)]")}>
      <div>
        <div className="flex min-h-6 items-center gap-2">
          <label htmlFor={id} className="text-sm font-medium">
            {schema.title ?? name}
          </label>
          {value !== undefined && !required && control && (
            <Button variant="ghost" size="icon-xs" title="Use the default" aria-label={`Use the default for ${schema.title ?? name}`} onClick={() => onChange(path, undefined)}>
              <RotateCcw />
            </Button>
          )}
        </div>
        {(schema.description || note) && <p className="text-sm text-muted-foreground">{[schema.description, note].filter(Boolean).join(" ")}</p>}
      </div>
      {control?.(id)}
    </div>
  )
}

type InputProps = FieldProps & { id: string }

function SwitchInput({ id, path, value, fallback, onChange }: InputProps) {
  return <Switch id={id} className="sm:justify-self-end" checked={(value ?? fallback) === true} onCheckedChange={(checked) => onChange(path, checked)} />
}

function ChoiceInput({ id, schema, path, value, fallback, onChange }: InputProps) {
  const options = (schema.enum ?? []).map(String)
  return (
    <Select value={String(value ?? fallback ?? "")} onValueChange={(picked) => onChange(path, schema.enum?.[options.indexOf(picked)])}>
      <SelectTrigger id={id} className="w-full">
        <SelectValue placeholder="Chart default" />
      </SelectTrigger>
      <SelectContent>
        {options.map((option) => (
          <SelectItem key={option} value={option}>
            {option}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

function hint(schema: Schema, fallback: Value | undefined) {
  if (fallback !== undefined && fallback !== null && fallback !== "") return String(fallback)
  const example = schema.examples?.[0]
  return example === undefined ? "" : `e.g. ${String(example)}`
}

function TextInput({ id, schema, path, value, fallback, onChange, suggestions }: InputProps) {
  const options = suggestions[schema["x-ui-widget"] ?? ""] ?? []
  return (
    <>
      <Input
        id={id}
        value={value === undefined || value === null ? "" : String(value)}
        placeholder={hint(schema, fallback)}
        list={options.length > 0 ? `${id}-options` : undefined}
        spellCheck={false}
        onChange={(event) => onChange(path, event.target.value === "" ? undefined : event.target.value)}
      />
      {options.length > 0 && (
        <datalist id={`${id}-options`}>
          {options.map((option) => (
            <option key={option} value={option} />
          ))}
        </datalist>
      )}
    </>
  )
}

function NumberInput({ id, schema, path, value, fallback, onChange }: InputProps) {
  return (
    <Input
      id={id}
      type="number"
      min={schema.minimum}
      max={schema.maximum}
      value={typeof value === "number" ? value : ""}
      placeholder={hint(schema, fallback)}
      onChange={(event) => onChange(path, Number.isNaN(event.target.valueAsNumber) ? undefined : event.target.valueAsNumber)}
    />
  )
}

/** Helm replaces whole lists, so the first change to a default list copies it into the file. */
function useList({ path, value, fallback, onChange }: InputProps) {
  const own = Array.isArray(value)
  const list = own ? value : Array.isArray(fallback) ? fallback : []
  return {
    own,
    list,
    add: (item: Value) => onChange(path, [...list, item]),
    remove: (index: number) => onChange(path, list.toSpliced(index, 1)),
    replace: (index: number, item: Value) => (own ? onChange([...path, index], item) : onChange(path, list.with(index, item))),
  }
}

function TextsInput(props: InputProps) {
  const { list, add, remove, replace } = useList(props)
  const title = props.schema.title ?? props.name
  const example = props.schema.items ? hint(props.schema.items, undefined) : ""
  return (
    <div className="grid gap-2">
      {list.map((item, index) => (
        <div key={index} className="flex max-w-lg gap-2">
          <Input
            id={index === 0 ? props.id : undefined}
            aria-label={`${title} ${index + 1}`}
            value={String(item ?? "")}
            placeholder={example}
            spellCheck={false}
            onChange={(event) => replace(index, event.target.value)}
          />
          <RemoveButton label={`Remove ${title} ${index + 1}`} onClick={() => remove(index)} />
        </div>
      ))}
      <AddButton onClick={() => add("")} />
    </div>
  )
}

function ItemsInput(props: InputProps) {
  const { own, list, add, remove, replace } = useList(props)
  const items = props.schema.items ?? {}
  const title = props.schema.title ?? props.name
  return (
    <div className="grid gap-3">
      {list.map((item, index) => (
        <div key={index} className="flex items-start gap-2 rounded-lg border bg-background p-4">
          <div className="min-w-0 flex-1">
            <Settings
              schema={items}
              path={own ? [...props.path, index] : []}
              values={isMap(item) ? item : {}}
              defaults={{}}
              suggestions={props.suggestions}
              onChange={(path, value) => (own ? props.onChange(path, value) : replace(index, withValue(isMap(item) ? item : {}, path, value)))}
            />
          </div>
          <RemoveButton label={`Remove ${title} ${index + 1}`} onClick={() => remove(index)} />
        </div>
      ))}
      <AddButton onClick={() => add({})} />
    </div>
  )
}

function withValue(item: Values, [key, ...rest]: Path, value: Value | undefined): Values {
  if (key === undefined) return item
  const { [key]: old, ...others } = item
  const inner = rest.length > 0 ? withValue(isMap(old) ? old : {}, rest, value) : value
  return inner === undefined ? others : { ...item, [key]: inner }
}

function RemoveButton({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <Button variant="ghost" size="icon-sm" className="text-muted-foreground" aria-label={label} title="Remove" onClick={onClick}>
      <Trash2 />
    </Button>
  )
}

function AddButton({ onClick }: { onClick: () => void }) {
  return (
    <Button variant="outline" size="sm" className="justify-self-start" onClick={onClick}>
      <Plus /> Add
    </Button>
  )
}

/** Keeps what is typed until it is valid, because half-written YAML can't be saved. */
function YamlInput({ id, path, value, fallback, onChange }: InputProps) {
  const current = toYaml(value)
  const [draft, setDraft] = useState<string>()
  const [problem, setProblem] = useState("")
  const text = draft ?? current
  return (
    <div className="grid gap-1">
      <textarea
        id={id}
        className="w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-[13px] leading-5 outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50"
        rows={Math.min(14, Math.max(2, (text || toYaml(fallback)).split("\n").length))}
        value={text}
        placeholder={isEmpty(fallback) ? "YAML" : toYaml(fallback)}
        spellCheck={false}
        onChange={(event) => setDraft(event.target.value)}
        onBlur={() => {
          if (draft === undefined) return
          try {
            onChange(path, fromYaml(draft))
            setDraft(undefined)
            setProblem("")
          } catch (error) {
            setProblem((error as Error).message.split("\n")[0] ?? "")
          }
        }}
      />
      {problem && <p className="text-sm text-destructive">{problem}</p>}
    </div>
  )
}

function isEmpty(value: Value | undefined) {
  return value === undefined || value === null || Object.keys(value).length === 0
}
