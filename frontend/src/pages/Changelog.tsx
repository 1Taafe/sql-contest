import { Box, Chip, Paper, Stack, Typography } from '@mui/material'
import { useTranslation } from 'react-i18next'
import pkg from '../../package.json'
import { CHANGELOG } from '../changelog'

/** Public history of app releases and their changes. */
export default function Changelog() {
  const { t } = useTranslation()
  return (
    <Box sx={{ display: 'flex', justifyContent: 'center' }}>
      <Box sx={{ width: '100%', maxWidth: 980 }}>
        <Typography variant="h4" sx={{ mb: 0.75 }}>
          {t('changelog.title')}
        </Typography>
        <Typography color="text.secondary" sx={{ mb: 3 }}>
          {t('changelog.subtitle')}
        </Typography>
        <Stack spacing={2.5}>
          {CHANGELOG.map((release) => {
            const current = release.version === pkg.version
            return (
              <Paper key={release.version} variant="outlined" sx={{ p: { xs: 2, sm: 3 } }}>
                <Stack
                  direction={{ xs: 'column', sm: 'row' }}
                  spacing={1}
                  sx={{ alignItems: { xs: 'flex-start', sm: 'center' }, mb: 2, flexWrap: 'wrap' }}
                >
                  <Typography variant="h5" sx={{ fontWeight: 700 }}>
                    Версия {release.version}
                  </Typography>
                  {current && <Chip size="small" color="primary" label={t('changelog.current')} />}
                  <Box sx={{ flexGrow: 1 }} />
                  <Typography variant="body2" color="text.secondary">
                    {release.date}
                  </Typography>
                </Stack>
                <Stack spacing={2}>
                  {release.sections.map((section) => (
                    <Box key={section.title}>
                      <Typography variant="subtitle1" sx={{ mb: 0.5 }}>
                        {section.title}
                      </Typography>
                      <Box component="ul" sx={{ m: 0, pl: 2.75, '& li': { mb: 0.5, lineHeight: 1.55, '&::marker': { color: 'text.secondary' } } }}>
                        {section.items.map((item) => (
                          <Typography component="li" variant="body2" key={item}>
                            {item}
                          </Typography>
                        ))}
                      </Box>
                    </Box>
                  ))}
                </Stack>
              </Paper>
            )
          })}
        </Stack>
      </Box>
    </Box>
  )
}
