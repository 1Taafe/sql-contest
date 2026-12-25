import { Box, Container, Typography } from '@mui/material'

/** A quiet footer shown at the bottom of every layout page. */
export default function Footer() {
  return (
    <Box
      component="footer"
      sx={{
        mt: 'auto',
        borderTop: 1,
        borderColor: 'divider',
        bgcolor: 'background.paper',
      }}
    >
      <Container maxWidth="xl" sx={{ py: { xs: 1.25, sm: 1.5 }, textAlign: 'left' }}>
        <Typography
          variant="body2"
          color="text.secondary"
          sx={{ fontSize: { xs: 12.5, sm: 13 }, letterSpacing: '0.04em', fontWeight: 500, opacity: 0.9 }}
        >
          ©{' '}
          <Box component="span" sx={{ color: 'text.primary', fontWeight: 600 }}>
            Dmitry Zayankovsky
          </Box>{' '}
          2026
        </Typography>
      </Container>
    </Box>
  )
}
