import { Box, Container, Typography } from '@mui/material'

/** A quiet footer shown at the bottom of every layout page. */
export default function Footer() {
  return (
    <Box
      component="footer"
      sx={{
        mt: 'auto',
        position: 'relative',
        borderTop: 1,
        borderColor: 'divider',
        bgcolor: 'background.paper',
        '&::before': {
          content: '""',
          position: 'absolute',
          top: -1,
          left: '50%',
          transform: 'translateX(-50%)',
          width: { xs: 96, sm: 180 },
          height: 1,
          bgcolor: 'primary.main',
          opacity: 0.55,
        },
      }}
    >
      <Container maxWidth="xl" sx={{ py: { xs: 2, sm: 2.5 }, textAlign: 'center' }}>
        <Typography
          variant="body2"
          color="text.secondary"
          sx={{ fontSize: { xs: 12.5, sm: 13 }, letterSpacing: '0.06em', fontWeight: 500, opacity: 0.9 }}
        >
          ©{' '}
          <Box component="span" sx={{ color: 'text.primary', fontWeight: 600, letterSpacing: '0.03em' }}>
            Dmitry Zayankovsky
          </Box>{' '}
          2026
        </Typography>
      </Container>
    </Box>
  )
}
