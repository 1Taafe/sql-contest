import { Paper } from '@mui/material'
import PrivacyPolicy from '../components/PrivacyPolicy'

/** Public page with the full personal data processing policy. */
export default function Privacy() {
  return (
    <Paper variant="outlined" sx={{ p: { xs: 2, sm: 3, md: 4 }, width: '100%' }}>
      <PrivacyPolicy />
    </Paper>
  )
}
