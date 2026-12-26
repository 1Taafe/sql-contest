import { Fragment, useMemo, type ReactNode } from 'react'
import {
  Box, Link, Paper, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Typography,
} from '@mui/material'
import { PRIVACY_POLICY } from '../privacyPolicy'

type Block =
  | { type: 'heading'; level: 1 | 2 | 3; text: string }
  | { type: 'paragraph'; lines: string[] }
  | { type: 'list'; items: string[] }
  | { type: 'table'; header: string[]; rows: string[][] }

function splitRow(line: string): string[] {
  return line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((cell) => cell.trim())
}

/** Parses the small Markdown subset used by the policy: headings, lists, tables and paragraphs. */
function parsePolicy(markdown: string): Block[] {
  const blocks: Block[] = []
  const lines = markdown.split(/\r?\n/)
  let i = 0
  const startsBlock = (line: string) => line.startsWith('#') || line.startsWith('|') || line.startsWith('- ') || line === '---'
  while (i < lines.length) {
    const line = lines[i].trim()
    if (!line || line === '---') {
      i++
      continue
    }
    if (line.startsWith('### ')) {
      blocks.push({ type: 'heading', level: 3, text: line.slice(4).trim() })
      i++
      continue
    }
    if (line.startsWith('## ')) {
      blocks.push({ type: 'heading', level: 2, text: line.slice(3).trim() })
      i++
      continue
    }
    if (line.startsWith('# ')) {
      blocks.push({ type: 'heading', level: 1, text: line.slice(2).trim() })
      i++
      continue
    }
    if (line.startsWith('|')) {
      const tableLines: string[] = []
      while (i < lines.length && lines[i].trim().startsWith('|')) {
        tableLines.push(lines[i])
        i++
      }
      if (tableLines.length >= 2) {
        blocks.push({
          type: 'table',
          header: splitRow(tableLines[0]),
          rows: tableLines.slice(2).map(splitRow),
        })
      }
      continue
    }
    if (line.startsWith('- ')) {
      const items: string[] = []
      while (i < lines.length && lines[i].trim().startsWith('- ')) {
        items.push(lines[i].trim().slice(2).trim())
        i++
      }
      blocks.push({ type: 'list', items })
      continue
    }
    const paragraph: string[] = []
    while (i < lines.length) {
      const current = lines[i].trim()
      if (!current || startsBlock(current)) break
      paragraph.push(current)
      i++
    }
    blocks.push({ type: 'paragraph', lines: paragraph })
  }
  return blocks
}

/** Renders **bold**, `code` and bare links inside one line of policy text. */
function inline(text: string): ReactNode[] {
  const out: ReactNode[] = []
  const re = /(\*\*[^*]+\*\*|`[^`]+`|https?:\/\/[^\s<>"',;)]+)/g
  let last = 0
  let match: RegExpExecArray | null
  while ((match = re.exec(text))) {
    if (match.index > last) out.push(text.slice(last, match.index))
    const token = match[0]
    if (token.startsWith('**')) {
      out.push(<Box component="strong" key={out.length} sx={{ fontWeight: 700 }}>{token.slice(2, -2)}</Box>)
    } else if (token.startsWith('`')) {
      out.push(
        <Box
          component="code"
          key={out.length}
          sx={{
            px: 0.5,
            py: 0.1,
            borderRadius: 0.75,
            bgcolor: 'action.hover',
            fontFamily: 'monospace',
            fontSize: '0.9em',
            overflowWrap: 'anywhere',
          }}
        >
          {token.slice(1, -1)}
        </Box>,
      )
    } else {
      out.push(
        <Link key={out.length} href={token} target="_blank" rel="noopener noreferrer" underline="hover">
          {token}
        </Link>,
      )
    }
    last = match.index + token.length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

/** Full text of the personal data processing policy. */
export default function PrivacyPolicy({ hideTitle = false }: { hideTitle?: boolean }) {
  const blocks = useMemo(() => parsePolicy(PRIVACY_POLICY), [])
  return (
    <Box sx={{ color: 'text.primary', '& > :first-of-type': { mt: 0 }, '& > :last-child': { mb: 0 } }}>
      {blocks.map((block, index) => {
        if (block.type === 'heading') {
          if (block.level === 1 && hideTitle) return null
          const variant = block.level === 1 ? 'h4' : block.level === 2 ? 'h5' : 'h6'
          const sx = block.level === 1
            ? { mb: 1.5, fontWeight: 700 }
            : block.level === 2
              ? { mt: 3.5, mb: 1.25, fontWeight: 700 }
              : { mt: 2.5, mb: 0.75, fontWeight: 700 }
          return (
            <Typography key={index} variant={variant} sx={sx}>
              {block.text}
            </Typography>
          )
        }
        if (block.type === 'paragraph') {
          return (
            <Typography key={index} variant="body2" sx={{ my: 1.25, lineHeight: 1.65 }}>
              {block.lines.map((line, lineIndex) => (
                <Fragment key={lineIndex}>
                  {lineIndex > 0 && <br />}
                  {inline(line)}
                </Fragment>
              ))}
            </Typography>
          )
        }
        if (block.type === 'list') {
          return (
            <Box
              component="ul"
              key={index}
              sx={{ my: 1.25, pl: 2.75, '& li': { mb: 0.5, lineHeight: 1.6, '&::marker': { color: 'text.secondary' } } }}
            >
              {block.items.map((item, itemIndex) => (
                <Typography component="li" variant="body2" key={itemIndex}>
                  {inline(item)}
                </Typography>
              ))}
            </Box>
          )
        }
        return (
          <TableContainer key={index} component={Paper} variant="outlined" sx={{ my: 1.75, overflowX: 'auto' }}>
            <Table size="small" sx={{ minWidth: 600, '& td, & th': { verticalAlign: 'top', lineHeight: 1.5 } }}>
              <TableHead sx={{ bgcolor: 'action.hover' }}>
                <TableRow>
                  {block.header.map((cell, cellIndex) => (
                    <TableCell key={cellIndex} sx={{ fontWeight: 700 }}>
                      {inline(cell)}
                    </TableCell>
                  ))}
                </TableRow>
              </TableHead>
              <TableBody>
                {block.rows.map((row, rowIndex) => (
                  <TableRow key={rowIndex}>
                    {row.map((cell, cellIndex) => (
                      <TableCell key={cellIndex}>{inline(cell)}</TableCell>
                    ))}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableContainer>
        )
      })}
    </Box>
  )
}
