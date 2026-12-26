import type { Dbms, SchemaDiagramInfo } from './api'

export interface SchemaReference {
  table: string
  column: string
}

export interface SchemaColumn {
  name: string
  type: string
  /** PK, FK, UK — as written in the Mermaid diagram. */
  keys: string[]
  comment: string
  notNull: boolean
  references?: SchemaReference
}

export interface SchemaRelation {
  left: string
  right: string
  leftCard: string
  rightCard: string
  label: string
}

export interface SchemaTable {
  name: string
  columns: SchemaColumn[]
  /** Names of the tables connected to this one by a relation. */
  related: string[]
}

export interface ParsedSchema {
  tables: SchemaTable[]
  relations: SchemaRelation[]
}

export interface SchemaDiagramSource extends SchemaDiagramInfo {
  diagramMode?: 'single' | 'per-dbms'
  diagrams?: Partial<Record<Dbms, SchemaDiagramInfo>>
}

/** Picks the diagram of the selected DBMS in per-DBMS mode, or the common one. */
export function schemaDiagramFor(schema: SchemaDiagramSource, dbms?: Dbms): SchemaDiagramInfo {
  if (schema.diagramMode === 'per-dbms') {
    if (dbms) return schema.diagrams?.[dbms] ?? { diagramType: 'none' }
    const first = Object.values(schema.diagrams ?? {}).find((d): d is SchemaDiagramInfo => !!d && d.diagramType !== 'none')
    return first ?? { diagramType: 'none' }
  }
  return {
    diagramType: schema.diagramType,
    diagramMermaid: schema.diagramMermaid,
    imageUrl: schema.imageUrl,
  }
}

/** Returns the schema object with its top-level diagram fields resolved for the DBMS. */
export function withSchemaDiagram<T extends SchemaDiagramSource>(schema: T, dbms?: Dbms): T {
  return { ...schema, ...schemaDiagramFor(schema, dbms) }
}

interface EntityName {
  id: string
  name: string
}

function parseEntityName(raw: string): EntityName {
  const s = raw.trim()
  // Mermaid allows an alias: `p[Person]` or `p["Person"]`.
  const alias = /^([^\s[]+)\s*\[\s*"?([^"\]]+)"?\s*\]$/.exec(s)
  if (alias) return { id: alias[1], name: alias[2].trim() }
  return { id: s.replace(/^"(.*)"$/, '$1'), name: s.replace(/^"(.*)"$/, '$1') }
}

function parseAttribute(line: string): SchemaColumn | null {
  let s = line.trim()
  let comment = ''
  const quote = /"([^"]*)"\s*$/.exec(s)
  if (quote) {
    comment = quote[1].trim()
    s = s.slice(0, quote.index).trim()
  }
  const parts = s.split(/\s+/)
  if (parts.length < 2) return null
  const type = parts[0]
  const name = parts[1].replace(/^"|"$/g, '')
  const keys = parts
    .slice(2)
    .join(' ')
    .split(/[\s,]+/)
    .filter(Boolean)
    .map((k) => k.toUpperCase())
  const notNull = /\bNOT\s+NULL\b/i.test(comment)
  return {
    name,
    type,
    keys,
    comment: comment.replace(/\bNOT\s+NULL\b/gi, '').trim(),
    notNull,
  }
}

const RELATION_RE = /^(.+?)\s+([|o}{]{2})(?:--|\.\.)([|o}{]{2})\s+(.+?)(?:\s*:\s*(.*))?$/

function singularize(name: string): string {
  const s = name.toLowerCase()
  if (s.endsWith('ies')) return s.slice(0, -3) + 'y'
  if (s.endsWith('ses')) return s.slice(0, -2)
  if (s.endsWith('s') && !s.endsWith('ss')) return s.slice(0, -1)
  return s
}

function referenceFromComment(comment: string): { table: string; column?: string } | null {
  const m = /^(?:->|→)\s*([A-Za-z_][\w$]*)(?:\.([A-Za-z_][\w$]*))?/.exec(comment.trim())
  return m ? { table: m[1], column: m[2] } : null
}

/**
 * Reads the subset of Mermaid ER syntax used by the admin schema editor:
 * entity blocks with attributes, keys and comments, and relationship lines.
 * Unknown Mermaid directives are ignored, so the parser never breaks a page.
 */
export function parseMermaidEr(code: string): ParsedSchema {
  const tables = new Map<string, SchemaTable>()
  const aliases = new Map<string, string>()
  const relations: SchemaRelation[] = []
  const relationKeys: Array<{ leftKey: string; rightKey: string }> = []
  let current: string | null = null

  const ensureTable = (entity: EntityName): SchemaTable => {
    const key = entity.id.toLowerCase()
    aliases.set(key, entity.name)
    let table = tables.get(key)
    if (!table) {
      table = { name: entity.name, columns: [], related: [] }
      tables.set(key, table)
    }
    return table
  }

  const resolveEntity = (raw: string): EntityName => {
    const e = parseEntityName(raw)
    const display = aliases.get(e.id.toLowerCase()) ?? e.name
    return { id: e.id, name: display }
  }

  for (const rawLine of code.split(/\r?\n/)) {
    const line = rawLine.trim()
    if (!line || line.startsWith('%%') || line === 'erDiagram' || line.startsWith('direction ')) continue
    if (current) {
      if (line === '}') {
        current = null
        continue
      }
      const table = tables.get(current)
      const col = parseAttribute(line)
      if (table && col) table.columns.push(col)
      continue
    }
    if (line.endsWith('{')) {
      const entity = parseEntityName(line.slice(0, -1))
      ensureTable(entity)
      current = entity.id.toLowerCase()
      continue
    }
    const rel = RELATION_RE.exec(line)
    if (rel) {
      const left = resolveEntity(rel[1])
      const right = resolveEntity(rel[4])
      const leftTable = ensureTable(left)
      const rightTable = ensureTable(right)
      const label = (rel[5] ?? '').trim().replace(/^"(.*)"$/, '$1')
      relations.push({ left: leftTable.name, right: rightTable.name, leftCard: rel[2], rightCard: rel[3], label })
      relationKeys.push({ leftKey: left.id.toLowerCase(), rightKey: right.id.toLowerCase() })
    }
  }

  // Link each table with the tables it is connected to (both directions).
  const relatedByKey = new Map<string, string[]>()
  const addRelated = (fromKey: string, toKey: string) => {
    if (fromKey === toKey) return
    const list = relatedByKey.get(fromKey) ?? []
    if (!list.includes(toKey)) list.push(toKey)
    relatedByKey.set(fromKey, list)
  }
  for (const { leftKey, rightKey } of relationKeys) {
    addRelated(leftKey, rightKey)
    addRelated(rightKey, leftKey)
  }
  for (const [key, table] of tables) {
    table.related = (relatedByKey.get(key) ?? []).map((relatedKey) => tables.get(relatedKey)?.name ?? relatedKey)
  }

  // Infer FK targets: first by column name (`mission_id` -> missions), then by
  // explicit comment (`-> missions.id`), then by elimination.
  for (const [tableKey, table] of tables) {
    const related = (relatedByKey.get(tableKey) ?? []).filter((key) => key !== tableKey)
    const fkColumns = table.columns.filter((c) => c.keys.includes('FK'))
    const usedRelated = new Set<string>()
    const assign = (col: SchemaColumn, targetKey: string, explicitColumn?: string) => {
      const target = tables.get(targetKey)
      if (!target) return
      const targetColumn =
        (explicitColumn && target.columns.find((c) => c.name.toLowerCase() === explicitColumn.toLowerCase())?.name) ||
        target.columns.find((c) => c.keys.includes('PK'))?.name ||
        target.columns.find((c) => c.name.toLowerCase() === 'id')?.name ||
        explicitColumn ||
        'id'
      col.references = { table: target.name, column: targetColumn }
      usedRelated.add(targetKey)
    }

    for (const col of fkColumns) {
      const explicit = referenceFromComment(col.comment)
      if (explicit) {
        const target = related.find((key) => {
          const targetTable = tables.get(key)
          return key === explicit.table.toLowerCase() || targetTable?.name.toLowerCase() === explicit.table.toLowerCase()
        })
        if (target) {
          assign(col, target, explicit.column)
          continue
        }
      }
      const base = col.name.toLowerCase().replace(/_(id|fk|key|code|no|num)$/, '')
      const match = related.find((key) => {
        if (usedRelated.has(key)) return false
        const targetTable = tables.get(key)
        const tableName = (targetTable?.name ?? key).toLowerCase()
        return key === base || tableName === base || singularize(key) === base || singularize(tableName) === base || key === singularize(base)
      })
      if (match) assign(col, match)
    }
    for (const col of fkColumns) {
      if (col.references) continue
      const remaining = related.filter((key) => !usedRelated.has(key))
      if (remaining.length > 0) assign(col, remaining[0])
    }
  }

  return { tables: [...tables.values()], relations }
}

/** Turns the parsed schema into the shape expected by CodeMirror's SQL autocomplete. */
export function buildSqlNamespace(parsed: ParsedSchema): Record<string, string[]> | undefined {
  if (parsed.tables.length === 0) return undefined
  const out: Record<string, string[]> = {}
  for (const table of parsed.tables) {
    out[table.name] = table.columns.map((c) => c.name)
  }
  return out
}
