import { Box, Container, Link, Stack, Typography } from '@mui/material'
import { Link as RouterLink } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import pkg from '../../package.json'

/** A quiet footer shown at the bottom of every layout page. */
export default function Footer() {
  const { t } = useTranslation()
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
        <Stack
          direction={{ xs: 'column', sm: 'row' }}
          spacing={{ xs: 0.5, sm: 2 }}
          sx={{ alignItems: { xs: 'flex-start', sm: 'center' }, flexWrap: 'wrap' }}
        >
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
            <Box component="span" sx={{ mx: 0.75, opacity: 0.5 }}>
              ·
            </Box>
            <Box
              component={RouterLink}
              to="/changelog"
              title={t('changelog.title')}
              sx={{
                color: 'text.primary',
                fontWeight: 600,
                textDecoration: 'none',
                '&:hover': { color: 'primary.main', textDecoration: 'underline' },
              }}
            >
              v{pkg.version}
            </Box>
          </Typography>
          <Link
            component={RouterLink}
            to="/privacy"
            underline="hover"
            variant="body2"
            color="text.secondary"
            sx={{ fontSize: { xs: 12.5, sm: 13 }, letterSpacing: '0.02em', opacity: 0.9 }}
          >
            {t('privacy.footerLink')}
          </Link>
        </Stack>
      </Container>
    </Box>
  )
}
