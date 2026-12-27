import { Box } from '@mui/material'
import { useTranslation } from 'react-i18next'

const loaderCss = `
.schema-loader-svg { width: 100%; height: auto; display: block; overflow: visible; }
.schema-loader-svg .sl-in {
  transform-box: fill-box;
  transform-origin: center;
  animation: sl-card-in .45s cubic-bezier(.23, 1, .32, 1) both;
}
.schema-loader-svg .sl-in-2 { animation-delay: .08s; }
.schema-loader-svg .sl-in-3 { animation-delay: .16s; }
.schema-loader-svg .sl-float {
  transform-box: fill-box;
  transform-origin: center;
  animation: sl-float 2.6s ease-in-out infinite;
}
.schema-loader-svg .sl-float-2 { animation-delay: .35s; }
.schema-loader-svg .sl-float-3 { animation-delay: .7s; }
.schema-loader-svg .sl-card-border { animation: sl-border 1.9s ease-in-out infinite; }
.schema-loader-svg .sl-head {
  transform-box: fill-box;
  transform-origin: left center;
  animation: sl-head 1.9s ease-in-out infinite;
}
.schema-loader-svg .sl-row {
  transform-box: fill-box;
  transform-origin: left center;
  animation: sl-row 1.9s cubic-bezier(.4, 0, .2, 1) infinite;
}
.schema-loader-svg .sl-link-base {
  stroke-dasharray: 1;
  stroke-dashoffset: 1;
  animation: sl-draw .4s ease-out .35s both;
}
.schema-loader-svg .sl-link-flow {
  stroke-dasharray: .24 .76;
  stroke-dashoffset: .24;
  opacity: 0;
  animation: sl-flow 1.4s linear .65s infinite;
}
.schema-loader-svg .sl-link-flow.f2 { animation-delay: .82s; }
.schema-loader-svg .sl-ring {
  transform-box: fill-box;
  transform-origin: center;
  animation: sl-ring 1.4s ease-out 1.75s infinite;
}
.schema-loader-svg .sl-ring.r2 { animation-delay: 1.92s; }
.schema-loader-svg .sl-dot { animation: sl-dot 2.2s ease-in-out infinite; }
@keyframes sl-card-in {
  0% { opacity: 0; transform: translateY(8px) scale(.9); }
  65% { opacity: 1; transform: translateY(-1.5px) scale(1.02); }
  100% { opacity: 1; transform: translateY(0) scale(1); }
}
@keyframes sl-float {
  0%, 100% { transform: translateY(0); }
  50% { transform: translateY(-2.5px); }
}
@keyframes sl-border {
  0%, 100% { stroke-opacity: .28; }
  50% { stroke-opacity: .6; }
}
@keyframes sl-head {
  0%, 100% { transform: scaleX(.72); opacity: .75; }
  45%, 65% { transform: scaleX(1); opacity: 1; }
}
@keyframes sl-row {
  0%, 8% { transform: scaleX(.22); opacity: .22; }
  32%, 68% { transform: scaleX(1); opacity: .72; }
  86%, 100% { transform: scaleX(.22); opacity: .22; }
}
@keyframes sl-draw { to { stroke-dashoffset: 0; } }
@keyframes sl-flow {
  0% { stroke-dashoffset: .24; opacity: 0; }
  8% { opacity: 1; }
  68% { opacity: 1; }
  80%, 100% { stroke-dashoffset: -1; opacity: 0; }
}
@keyframes sl-ring {
  0% { transform: scale(.55); opacity: .85; }
  55%, 100% { transform: scale(2.8); opacity: 0; }
}
@keyframes sl-dot { 0%, 100% { opacity: .55; } 50% { opacity: 1; } }
`

function Row({ x, y, width, delay }: { x: number; y: number; width: number; delay: number }) {
  return (
    <rect
      className="sl-row"
      x={x}
      y={y}
      width={width}
      height="3"
      rx="1.5"
      fill="var(--mui-palette-text-secondary)"
      style={{ animationDelay: `${delay}s` }}
    />
  )
}

/** Minimalistic animated "ER schema is assembling" loader. */
export default function SchemaLoader() {
  const { t } = useTranslation()
  const border = 'var(--mui-palette-text-secondary)'
  return (
    <Box
      role="status"
      aria-label={t('common.loading')}
      sx={{ width: { xs: 120, sm: 136 }, display: 'flex', justifyContent: 'center' }}
    >
      <style>{loaderCss}</style>
      <svg className="schema-loader-svg" viewBox="0 0 120 90" aria-hidden="true">
        <g fill="none" strokeLinecap="round">
          <path
            className="sl-link-base"
            pathLength={1}
            d="M29 40 C29 48 42 46 48 54"
            stroke={border}
            strokeOpacity=".3"
            strokeWidth="1.4"
          />
          <path
            className="sl-link-base"
            pathLength={1}
            d="M91 44 C91 50 78 47 72 54"
            stroke={border}
            strokeOpacity=".3"
            strokeWidth="1.4"
          />
          <path
            className="sl-link-flow"
            pathLength={1}
            d="M29 40 C29 48 42 46 48 54"
            stroke="var(--mui-palette-primary-main)"
            strokeWidth="2"
          />
          <path
            className="sl-link-flow f2"
            pathLength={1}
            d="M91 44 C91 50 78 47 72 54"
            stroke="var(--mui-palette-primary-main)"
            strokeWidth="2"
          />
        </g>

        <g className="sl-in sl-in-1">
          <g className="sl-float">
            <rect
              className="sl-card-border"
              x="6" y="8" width="46" height="32" rx="6"
              fill="var(--mui-palette-background-paper)"
              stroke={border}
              strokeOpacity=".35"
              strokeWidth="1.4"
            />
            <rect className="sl-head" x="11" y="12" width="18" height="3.5" rx="1.75" fill="var(--mui-palette-primary-main)" />
            <Row x={11} y={20} width={30} delay={0} />
            <Row x={11} y={26} width={23} delay={0.16} />
            <Row x={11} y={32} width={27} delay={0.32} />
          </g>
        </g>

        <g className="sl-in sl-in-2">
          <g className="sl-float sl-float-2">
            <rect
              className="sl-card-border"
              x="68" y="14" width="46" height="30" rx="6"
              fill="var(--mui-palette-background-paper)"
              stroke={border}
              strokeOpacity=".35"
              strokeWidth="1.4"
            />
            <rect className="sl-head" x="73" y="18" width="20" height="3.5" rx="1.75" fill="var(--mui-palette-primary-main)" style={{ animationDelay: '.18s' }} />
            <Row x={73} y={25} width={31} delay={0.12} />
            <Row x={73} y={31} width={22} delay={0.28} />
            <Row x={73} y={37} width={26} delay={0.44} />
          </g>
        </g>

        <g className="sl-in sl-in-3">
          <g className="sl-float sl-float-3">
            <rect
              className="sl-card-border"
              x="37" y="54" width="46" height="30" rx="6"
              fill="var(--mui-palette-background-paper)"
              stroke={border}
              strokeOpacity=".35"
              strokeWidth="1.4"
            />
            <rect className="sl-head" x="42" y="58" width="20" height="3.5" rx="1.75" fill="var(--mui-palette-primary-main)" style={{ animationDelay: '.36s' }} />
            <Row x={42} y={65} width={28} delay={0.24} />
            <Row x={42} y={71} width={21} delay={0.4} />
            <Row x={42} y={77} width={25} delay={0.56} />
          </g>
        </g>

        <circle className="sl-ring" cx="48" cy="54" r="2.8" fill="none" stroke="var(--mui-palette-primary-main)" strokeWidth="1.2" />
        <circle className="sl-ring r2" cx="72" cy="54" r="2.8" fill="none" stroke="var(--mui-palette-primary-main)" strokeWidth="1.2" />
        <circle className="sl-dot" cx="48" cy="54" r="2.5" fill="var(--mui-palette-primary-main)" />
        <circle className="sl-dot" cx="72" cy="54" r="2.5" fill="var(--mui-palette-primary-main)" style={{ animationDelay: '.35s' }} />
      </svg>
    </Box>
  )
}
