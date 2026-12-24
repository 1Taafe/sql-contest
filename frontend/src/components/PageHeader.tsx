import type { ReactNode } from 'react'
import { Box, Stack } from '@mui/material'

/**
 * A page title with its action buttons. On wide screens the actions sit to the
 * right of the title; on narrow screens they move below it and wrap as a row
 * instead of stretching into huge full-width buttons or squeezing the title.
 */
export default function PageHeader({ title, actions }: { title: ReactNode; actions?: ReactNode }) {
  return (
    <Stack
      direction={{ xs: 'column', md: 'row' }}
      spacing={1.5}
      useFlexGap
      sx={{ alignItems: { xs: 'flex-start', md: 'center' }, flexWrap: 'wrap' }}
    >
      <Box sx={{ flex: { md: '1 1 360px' }, width: { xs: '100%', md: 'auto' }, minWidth: 0 }}>{title}</Box>
      {actions && (
        <Stack
          direction="row"
          spacing={1}
          useFlexGap
          sx={{ flexWrap: 'wrap', alignItems: 'center', maxWidth: '100%' }}
        >
          {actions}
        </Stack>
      )}
    </Stack>
  )
}
