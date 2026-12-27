import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, FormControlLabel, IconButton, Paper, Stack, Switch, ToggleButton, Typography } from '@mui/material'
import { useColorScheme } from '@mui/material/styles'
import CloseIcon from '@mui/icons-material/Close'
import CheckCircleIcon from '@mui/icons-material/CheckCircle'
import BrightnessAutoIcon from '@mui/icons-material/BrightnessAuto'
import LightModeIcon from '@mui/icons-material/LightMode'
import DarkModeIcon from '@mui/icons-material/DarkMode'
import { useTranslation } from 'react-i18next'
import { COLOR_THEMES, colorThemeSwatches, useColorTheme } from '../theme'
import { usePet, type PetId } from '../pet'
import { PetArt } from './Pet'

const PETS: PetId[] = ['cat', 'bison']

/** Appearance settings: light/dark/system mode, the color palette and the pet companion. */
export default function AppearanceDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation()
  const { mode, systemMode, setMode } = useColorScheme()
  const { colorTheme, setColorTheme, appearance, setAppearance } = useColorTheme()
  const { enabled: petEnabled, pet, setEnabled: setPetEnabled, setPet } = usePet()
  const currentMode = mode ?? 'system'
  const scheme: 'light' | 'dark' = currentMode === 'dark' || (currentMode === 'system' && systemMode === 'dark') ? 'dark' : 'light'

  return (
    <Dialog open onClose={onClose} maxWidth="sm" fullWidth>
      <DialogTitle sx={{ display: 'flex', alignItems: 'center' }}>
        <Box sx={{ flexGrow: 1 }}>{t('theme.settingsTitle')}</Box>
        <IconButton onClick={onClose} aria-label={t('common.close')}>
          <CloseIcon />
        </IconButton>
      </DialogTitle>
      <DialogContent dividers>
        <Stack spacing={3}>
          <Box>
            <Typography variant="subtitle2" sx={{ mb: 1 }}>
              {t('theme.mode')}
            </Typography>
            <Box
              role="group"
              aria-label={t('theme.mode')}
              sx={{ display: 'grid', gap: 1, gridTemplateColumns: { xs: '1fr', sm: 'repeat(3, minmax(0, 1fr))' } }}
            >
              {([
                ['system', t('theme.modeSystem'), <BrightnessAutoIcon key="icon" fontSize="small" sx={{ mr: 0.75 }} />],
                ['light', t('theme.modeLight'), <LightModeIcon key="icon" fontSize="small" sx={{ mr: 0.75 }} />],
                ['dark', t('theme.modeDark'), <DarkModeIcon key="icon" fontSize="small" sx={{ mr: 0.75 }} />],
              ] as const).map(([value, label, icon]) => (
                <ToggleButton
                  key={value}
                  value={value}
                  size="small"
                  selected={currentMode === value}
                  onChange={() => setMode(value)}
                  sx={{ justifyContent: 'flex-start', py: 1 }}
                >
                  {icon}
                  {label}
                </ToggleButton>
              ))}
            </Box>
          </Box>

          <Box>
            <Typography variant="subtitle2" sx={{ mb: 0.5 }}>
              {t('theme.style')}
            </Typography>
            <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
              {t('theme.styleHint')}
            </Typography>
            <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' } }}>
              <Paper
                component="button"
                type="button"
                variant="outlined"
                onClick={() => setAppearance('palettes')}
                aria-pressed={appearance === 'palettes'}
                sx={{
                  display: 'flex', alignItems: 'center', gap: 1.5, p: 1.5, textAlign: 'left',
                  cursor: 'pointer', font: 'inherit', color: 'inherit',
                  borderColor: appearance === 'palettes' ? 'primary.main' : 'divider',
                  borderWidth: appearance === 'palettes' ? 2 : 1,
                  bgcolor: appearance === 'palettes' ? 'action.selected' : 'background.paper',
                  '&:hover': { borderColor: 'primary.main', bgcolor: appearance === 'palettes' ? 'action.selected' : 'action.hover' },
                }}
              >
                <Box
                  aria-hidden
                  sx={{ display: 'flex', width: 54, height: 34, flexShrink: 0, borderRadius: 1, overflow: 'hidden', border: 1, borderColor: 'divider' }}
                >
                  {colorThemeSwatches(colorTheme, scheme).map((color, i) => (
                    <Box key={i} sx={{ flex: 1, bgcolor: color }} />
                  ))}
                </Box>
                <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                  <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                    <Typography variant="subtitle2">{t('theme.stylePalettes')}</Typography>
                    {appearance === 'palettes' && <CheckCircleIcon color="primary" sx={{ fontSize: 18 }} />}
                  </Stack>
                  <Typography variant="caption" color="text.secondary" component="div">
                    {t('theme.stylePalettesHint')}
                  </Typography>
                </Box>
              </Paper>
              <Paper
                component="button"
                type="button"
                variant="outlined"
                onClick={() => setAppearance('glass')}
                aria-pressed={appearance === 'glass'}
                sx={{
                  display: 'flex', alignItems: 'center', gap: 1.5, p: 1.5, textAlign: 'left',
                  cursor: 'pointer', font: 'inherit', color: 'inherit',
                  borderColor: appearance === 'glass' ? 'primary.main' : 'divider',
                  borderWidth: appearance === 'glass' ? 2 : 1,
                  bgcolor: appearance === 'glass' ? 'action.selected' : 'background.paper',
                  '&:hover': { borderColor: 'primary.main', bgcolor: appearance === 'glass' ? 'action.selected' : 'action.hover' },
                }}
              >
                <Box
                  aria-hidden
                  sx={{
                    position: 'relative', width: 54, height: 34, flexShrink: 0, borderRadius: 1.5, overflow: 'hidden',
                    border: 1, borderColor: 'divider',
                    background: 'linear-gradient(135deg, #cfe9ff 0%, #ded7ff 48%, #ffd9e4 100%)',
                  }}
                >
                  <Box
                    sx={{
                      position: 'absolute', left: 6, top: 5, width: 22, height: 14, borderRadius: '6px 6px 6px 2px',
                      bgcolor: 'rgba(255,255,255,0.55)', border: '1px solid rgba(255,255,255,0.75)',
                      backdropFilter: 'blur(4px)', boxShadow: '0 3px 8px -3px rgba(20,30,60,0.45)',
                    }}
                  />
                  <Box
                    sx={{
                      position: 'absolute', right: 5, bottom: 4, width: 18, height: 12, borderRadius: 1,
                      bgcolor: 'rgba(255,255,255,0.36)', border: '1px solid rgba(255,255,255,0.65)',
                      backdropFilter: 'blur(4px)',
                    }}
                  />
                </Box>
                <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                  <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                    <Typography variant="subtitle2">{t('theme.styleGlass')}</Typography>
                    {appearance === 'glass' && <CheckCircleIcon color="primary" sx={{ fontSize: 18 }} />}
                  </Stack>
                  <Typography variant="caption" color="text.secondary" component="div">
                    {t('theme.styleGlassHint')}
                  </Typography>
                </Box>
              </Paper>
            </Box>
          </Box>

          {appearance === 'palettes' && (
          <Box>
            <Typography variant="subtitle2" sx={{ mb: 0.5 }}>
              {t('theme.palette')}
            </Typography>
            <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
              {t('theme.paletteHint')}
            </Typography>
            <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' } }}>
              {COLOR_THEMES.map((item) => {
                const active = item.id === colorTheme
                return (
                  <Paper
                    key={item.id}
                    component="button"
                    type="button"
                    variant="outlined"
                    onClick={() => setColorTheme(item.id)}
                    aria-pressed={active}
                    sx={{
                      display: 'flex', alignItems: 'center', gap: 1.5, p: 1.5, textAlign: 'left',
                      cursor: 'pointer', font: 'inherit', color: 'inherit',
                      borderColor: active ? 'primary.main' : 'divider',
                      borderWidth: active ? 2 : 1,
                      bgcolor: active ? 'action.selected' : 'background.paper',
                      '&:hover': { borderColor: 'primary.main', bgcolor: active ? 'action.selected' : 'action.hover' },
                    }}
                  >
                    <Box
                      aria-hidden
                      sx={{ display: 'flex', width: 54, height: 34, flexShrink: 0, borderRadius: 1, overflow: 'hidden', border: 1, borderColor: 'divider' }}
                    >
                      {colorThemeSwatches(item.id, scheme).map((color, i) => (
                        <Box key={i} sx={{ flex: 1, bgcolor: color }} />
                      ))}
                    </Box>
                    <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                      <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                        <Typography variant="subtitle2">{t(`theme.palettes.${item.id}`)}</Typography>
                        {active && <CheckCircleIcon color="primary" sx={{ fontSize: 18 }} />}
                      </Stack>
                      <Typography variant="caption" color="text.secondary" component="div">
                        {t(`theme.palettes.${item.id}Hint`)}
                      </Typography>
                    </Box>
                  </Paper>
                )
              })}
            </Box>
          </Box>
          )}

          <Box>
            <Typography variant="subtitle2" sx={{ mb: 0.5 }}>
              {t('theme.pet')}
            </Typography>
            <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
              {t('theme.petHint')}
            </Typography>
            <FormControlLabel
              control={<Switch checked={petEnabled} onChange={(e) => setPetEnabled(e.target.checked)} />}
              label={t('theme.petEnabled')}
              sx={{ mb: 1 }}
            />
            <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' } }}>
              {PETS.map((id) => {
                const active = pet === id
                return (
                  <Paper
                    key={id}
                    component="button"
                    type="button"
                    variant="outlined"
                    onClick={() => setPet(id)}
                    aria-pressed={active}
                    sx={{
                      display: 'flex', alignItems: 'center', gap: 1.5, p: 1.5, textAlign: 'left',
                      cursor: 'pointer', font: 'inherit', color: 'inherit',
                      opacity: petEnabled ? 1 : 0.55,
                      borderColor: active ? 'primary.main' : 'divider',
                      borderWidth: active ? 2 : 1,
                      bgcolor: active ? 'action.selected' : 'background.paper',
                      '&:hover': { borderColor: 'primary.main', bgcolor: active ? 'action.selected' : 'action.hover' },
                    }}
                  >
                    <Box
                      aria-hidden
                      sx={{
                        display: 'grid', placeItems: 'center', width: 54, height: 54, flexShrink: 0,
                        borderRadius: 2, bgcolor: 'action.hover', border: 1, borderColor: 'divider',
                      }}
                    >
                      <Box sx={{ width: 44, height: 44 }}>
                        <PetArt pet={id} reaction="idle" live={false} />
                      </Box>
                    </Box>
                    <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                      <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                        <Typography variant="subtitle2">{t(`theme.pets.${id}.name`)}</Typography>
                        {active && <CheckCircleIcon color="primary" sx={{ fontSize: 18 }} />}
                      </Stack>
                      <Typography variant="caption" color="text.secondary" component="div">
                        {t(`theme.pets.${id}.hint`)}
                      </Typography>
                    </Box>
                  </Paper>
                )
              })}
            </Box>
          </Box>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t('theme.done')}</Button>
      </DialogActions>
    </Dialog>
  )
}
