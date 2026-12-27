import { useCallback, useEffect, useRef, useState } from 'react'
import { Box, Tooltip } from '@mui/material'
import { keyframes } from '@mui/material/styles'
import { useTranslation } from 'react-i18next'
import { subscribePetEvents, usePet, type PetEvent, type PetId } from '../pet'

export type PetReaction = 'idle' | 'typing' | 'running' | 'happy' | 'sad'

const float = keyframes`
  0%, 100% { transform: translateY(0); }
  50% { transform: translateY(-3px); }
`

const bubbleIn = keyframes`
  from { opacity: 0; transform: translateX(8px) scale(.94); }
  to { opacity: 1; transform: translateX(0) scale(1); }
`

type PhraseKind = 'praise' | 'encourage' | 'pending' | 'click'

const PHRASES: Record<PetId, Record<PhraseKind, string[]>> = {
  cat: {
    praise: [
      'Мур-мур! Идеально получилось!',
      'Вот это запрос! Я аж зажмурился от удовольствия.',
      'Блестяще! Хвост сам закрутился от радости.',
      'Точно в цель! Я тобой горжусь.',
      'Мррр… Красота, а не решение!',
      'Ух ты! Лучше, чем я ожидал!',
      'Принято! Лапки сами пустились в пляс.',
      'Отличная работа! Я верил в тебя.',
      'Мяу! Это было мощно.',
      'Победа! Ещё один шаг к успеху.',
      'Браво! Даже усы от восторга дёргаются.',
      'Супер! Так держать!',
    ],
    encourage: [
      'Не получилось? Ничего страшного, попробуй ещё раз!',
      'Хм, пока не то… Но я в тебя верю!',
      'Не расстраивайся, у тебя обязательно получится!',
      'Ошибка — это просто ещё одна попытка. Вперёд!',
      'Я всё ещё болею за тебя! Попробуй снова.',
      'Бывает! Даже я иногда путаю лапы, а потом всё выходит.',
      'Не сдавайся! У тебя всё получится.',
      'Почти-почти! Ещё чуть-чуть терпения.',
      'Спокойно, вдох-выдох — и ещё разок.',
      'Пусть следующая попытка станет победной!',
      'Не переживай, я рядом. Ты справишься!',
      'У каждого мастера были ошибки. Продолжай!',
    ],
    pending: [
      'Отправил на проверку? Буду ждать вместе с тобой.',
      'Решение ушло жюри. Я скрестил лапки за удачу!',
      'Принято! Теперь остаётся только немного подождать.',
      'Пусть проверка будет доброй! Я в тебя верю.',
      'Отправлено! Мурчу в ожидании результата.',
    ],
    click: [
      'Мур-мур!',
      'Мяу! Приятно.',
      'Ещё разок? Мур.',
      'Фыр-фыр, я не сплю, я думаю!',
    ],
  },
  bison: {
    praise: [
      'Здорово! Прямо дух захватывает!',
      'Вот это да! Настоящая победа!',
      'Ты справился! Я гордо поднимаю рога.',
      'Отменно! Так держать!',
      'Мощно! Я аж притопнул от радости.',
      'Идеально! Кажется, я стал чуть пушистее от счастья.',
      'Ух ты! Сделано на отлично.',
      'Красота! Ты настоящий мастер.',
      'Блестящий результат! Продолжай в том же духе.',
      'Победа! Я знал, что у тебя получится.',
      'Сильно! Настоящий зубр так и должен решать.',
      'Засчитано! Радостно топаю копытами.',
    ],
    encourage: [
      'Не вышло? Не беда! Настоящие зубры не сдаются.',
      'Упрямство — наше второе имя. Попробуй ещё раз!',
      'Ошибка — не приговор. Я верю в тебя!',
      'Топай дальше, у тебя всё получится!',
      'Ничего страшного! Даже в степи бывает туман.',
      'Сделай вдох, расправь плечи — и снова вперёд!',
      'Не сдавайся, у тебя отличный потенциал!',
      'Я рядом и поддерживаю. В следующий раз выйдет!',
      'Не переживай, у тебя ещё будут попытки.',
      'Вперёд! Я чувствую, что победа близко.',
      'Споткнулся? Вставай и иди дальше.',
      'Не всё сразу. Зато потом будет чем гордиться!',
    ],
    pending: [
      'Отправил на проверку? Я подожду вместе с тобой.',
      'Пусть жюри оценит по достоинству!',
      'Решение ушло. Гордо жду результата.',
      'Принято! Теперь немного терпения.',
      'Надеюсь, проверка будет благосклонной!',
    ],
    click: [
      'Му!',
      'Хм, щекотно!',
      'Я не сплю, я охраняю твой запрос.',
      'Ещё разок — и я совсем разомлею.',
    ],
  },
}

function pickPhrase(pet: PetId, kind: PhraseKind, avoid: string): string {
  const list = PHRASES[pet][kind]
  const pool = list.filter((item) => item !== avoid)
  const from = pool.length > 0 ? pool : list
  return from[Math.floor(Math.random() * from.length)]
}

const petCss = `
.pet-root { transform-box: view-box; }
.pet-root g, .pet-root path, .pet-root ellipse, .pet-root circle { transform-box: view-box; }
.pet-static, .pet-static * { animation: none !important; }
.pet-svg { width: 100%; height: 100%; overflow: visible; display: block; }
.pet-breathe { transform-origin: 40px 68px; animation: pet-breathe 3.2s ease-in-out infinite; }
.pet-tail { transform-origin: 57px 58px; animation: pet-tail 2.8s ease-in-out infinite; }
.pet-bison .pet-tail { transform-origin: 61px 51px; animation: pet-tail 3.4s ease-in-out infinite; }
.pet-eyes { transform-origin: 40px 35px; animation: pet-blink 4.4s infinite; }
.pet-shadow { transform-origin: 40px 71px; animation: pet-shadow 3.2s ease-in-out infinite; }
.pet-root.pet-typing .pet-tail { animation-duration: 1.1s; }
.pet-root.pet-running .pet-root-inner { animation: pet-bob 0.55s ease-in-out infinite; }
.pet-root.pet-running .pet-tail { animation: pet-tail-run 0.5s ease-in-out infinite; }
.pet-root.pet-happy { animation: pet-hop 0.55s ease-in-out 2; }
.pet-root.pet-happy .pet-tail { animation: pet-tail-happy 0.45s ease-in-out infinite; }
.pet-root.pet-sad { animation: pet-shake 0.42s ease-in-out 1; }
.pet-root.pet-sad .pet-head { transform: translateY(1.5px); }
@keyframes pet-breathe { 0%, 100% { transform: scaleY(1); } 50% { transform: scaleY(1.025); } }
@keyframes pet-blink { 0%, 92%, 100% { transform: scaleY(1); } 95% { transform: scaleY(0.12); } }
@keyframes pet-tail { 0%, 100% { transform: rotate(-4deg); } 50% { transform: rotate(8deg); } }
@keyframes pet-tail-run { 0%, 100% { transform: rotate(-13deg); } 50% { transform: rotate(15deg); } }
@keyframes pet-tail-happy { 0%, 100% { transform: rotate(-18deg); } 50% { transform: rotate(18deg); } }
@keyframes pet-bob { 0%, 100% { transform: translateY(0); } 50% { transform: translateY(-2px); } }
@keyframes pet-hop { 0%, 100% { transform: translateY(0) scale(1); } 45% { transform: translateY(-7px) scale(1.03); } 75% { transform: translateY(0) scale(0.98); } }
@keyframes pet-shake { 0%, 100% { transform: translateX(0); } 25% { transform: translateX(-2.5px); } 75% { transform: translateX(2.5px); } }
@keyframes pet-shadow { 0%, 100% { transform: scaleX(1); opacity: .12; } 50% { transform: scaleX(.92); opacity: .08; } }
`

function CatArt({ reaction }: { reaction: PetReaction }) {
  const happy = reaction === 'happy'
  const sad = reaction === 'sad'
  return (
    <svg viewBox="0 0 80 80" className={`pet-svg pet-root pet-cat pet-${reaction}`} aria-hidden="true">
      <ellipse className="pet-shadow" cx="40" cy="71" rx="23" ry="4" fill="currentColor" />
      <g className="pet-root-inner">
        <path
          className="pet-tail"
          d="M57 58C68 58 74 49 68 41"
          fill="none"
          stroke="var(--mui-palette-primary-main)"
          strokeWidth="4"
          strokeLinecap="round"
        />
        <g className="pet-breathe">
          <path
            d="M22 63C18 49 25 39 40 39C55 39 62 49 58 63C56 68 49 70 40 70C31 70 24 68 22 63Z"
            fill="var(--mui-palette-background-paper)"
            stroke="var(--mui-palette-text-primary)"
            strokeWidth="2.3"
          />
          <path d="M27 54Q40 60 53 54" fill="none" stroke="var(--mui-palette-primary-main)" strokeWidth="3.2" strokeLinecap="round" />
          <circle cx="40" cy="57.5" r="2.7" fill="var(--mui-palette-primary-main)" />
          <g className="pet-head">
            <path
              d="M26 27L23 11L37 21Z"
              fill="var(--mui-palette-background-paper)"
              stroke="var(--mui-palette-text-primary)"
              strokeWidth="2.3"
              strokeLinejoin="round"
            />
            <path
              d="M54 27L57 11L43 21Z"
              fill="var(--mui-palette-background-paper)"
              stroke="var(--mui-palette-text-primary)"
              strokeWidth="2.3"
              strokeLinejoin="round"
            />
            <path d="M27.5 21L25.5 15.5L31 19.5Z" fill="var(--mui-palette-primary-main)" opacity="0.55" />
            <path d="M52.5 21L54.5 15.5L49 19.5Z" fill="var(--mui-palette-primary-main)" opacity="0.55" />
            <path
              d="M23 36C23 25 30 20 40 20C50 20 57 25 57 36C57 45 50 51 40 51C30 51 23 45 23 36Z"
              fill="var(--mui-palette-background-paper)"
              stroke="var(--mui-palette-text-primary)"
              strokeWidth="2.3"
            />
            {happy ? (
              <g fill="none" stroke="var(--mui-palette-text-primary)" strokeWidth="2.2" strokeLinecap="round">
                <path d="M31 36Q34 32.5 37 36" />
                <path d="M43 36Q46 32.5 49 36" />
              </g>
            ) : sad ? (
              <g fill="none" stroke="var(--mui-palette-text-primary)" strokeWidth="2.1" strokeLinecap="round">
                <path d="M31 34.5L36.5 37" />
                <path d="M49 34.5L43.5 37" />
              </g>
            ) : (
              <g className="pet-eyes" fill="var(--mui-palette-text-primary)">
                <circle cx="34" cy="35.5" r="1.8" />
                <circle cx="46" cy="35.5" r="1.8" />
              </g>
            )}
            <path d="M38 40.5L42 40.5L40 42.5Z" fill="var(--mui-palette-primary-main)" />
            {happy ? (
              <path d="M35.5 44Q40 48 44.5 44" fill="none" stroke="var(--mui-palette-text-primary)" strokeWidth="1.7" strokeLinecap="round" />
            ) : sad ? (
              <path d="M36 45.5Q40 43 44 45.5" fill="none" stroke="var(--mui-palette-text-primary)" strokeWidth="1.7" strokeLinecap="round" />
            ) : (
              <path
                d="M40 42.5V44.5M40 44.5Q37.5 46 36 44.8M40 44.5Q42.5 46 44 44.8"
                fill="none"
                stroke="var(--mui-palette-text-primary)"
                strokeWidth="1.5"
                strokeLinecap="round"
              />
            )}
            <circle cx="28.5" cy="41" r="2.2" fill="var(--mui-palette-primary-main)" opacity="0.25" />
            <circle cx="51.5" cy="41" r="2.2" fill="var(--mui-palette-primary-main)" opacity="0.25" />
            <g stroke="var(--mui-palette-text-secondary)" strokeWidth="1.1" strokeLinecap="round" opacity="0.7">
              <path d="M17 38L24 39.5M17 43L24 43" />
              <path d="M63 38L56 39.5M63 43L56 43" />
            </g>
          </g>
        </g>
      </g>
    </svg>
  )
}

function BisonArt({ reaction }: { reaction: PetReaction }) {
  const happy = reaction === 'happy'
  const sad = reaction === 'sad'
  return (
    <svg viewBox="0 0 80 80" className={`pet-svg pet-root pet-bison pet-${reaction}`} aria-hidden="true">
      <ellipse className="pet-shadow" cx="40" cy="71" rx="24" ry="4" fill="currentColor" />
      <g className="pet-root-inner">
        <path
          className="pet-tail"
          d="M60 51Q71 53 67 65"
          fill="none"
          stroke="var(--mui-palette-primary-main)"
          strokeWidth="3.6"
          strokeLinecap="round"
        />
        <circle className="pet-tail" cx="67" cy="66" r="3" fill="var(--mui-palette-primary-main)" />
        <g className="pet-breathe">
          <path
            d="M15 64C11 48 17 34 30 31C35 24 45 24 50 31C63 34 69 48 65 64C61 69 50 70 40 70C30 70 19 69 15 64Z"
            fill="var(--mui-palette-primary-main)"
          />
          <path d="M25 66V70M55 66V70" stroke="var(--mui-palette-primary-dark)" strokeWidth="6" strokeLinecap="round" />
          <g className="pet-head">
            <path d="M26 25Q19 16 27 12" fill="none" stroke="var(--mui-palette-text-primary)" strokeWidth="3" strokeLinecap="round" />
            <path d="M54 25Q61 16 53 12" fill="none" stroke="var(--mui-palette-text-primary)" strokeWidth="3" strokeLinecap="round" />
            <ellipse cx="23.5" cy="27" rx="4" ry="2.6" fill="var(--mui-palette-primary-dark)" transform="rotate(-28 23.5 27)" />
            <ellipse cx="56.5" cy="27" rx="4" ry="2.6" fill="var(--mui-palette-primary-dark)" transform="rotate(28 56.5 27)" />
            <path
              d="M24 35C24 25 30 21 40 21C50 21 56 25 56 35C56 44 49 50 40 50C31 50 24 44 24 35Z"
              fill="var(--mui-palette-primary-main)"
            />
            <path d="M35 21Q40 14 45 21Q40 19 35 21Z" fill="var(--mui-palette-primary-dark)" />
            {happy ? (
              <g fill="none" stroke="var(--mui-palette-background-paper)" strokeWidth="2.2" strokeLinecap="round">
                <path d="M31 36Q34 32.5 37 36" />
                <path d="M43 36Q46 32.5 49 36" />
              </g>
            ) : sad ? (
              <g fill="none" stroke="var(--mui-palette-background-paper)" strokeWidth="2.1" strokeLinecap="round">
                <path d="M31 34.5L36.5 37" />
                <path d="M49 34.5L43.5 37" />
              </g>
            ) : (
              <g className="pet-eyes" fill="var(--mui-palette-background-paper)">
                <circle cx="34" cy="35.5" r="1.8" />
                <circle cx="46" cy="35.5" r="1.8" />
              </g>
            )}
            <ellipse cx="40" cy="43.5" rx="11" ry="7.5" fill="var(--mui-palette-background-paper)" opacity="0.9" />
            <circle cx="36" cy="42.7" r="1.3" fill="var(--mui-palette-text-primary)" />
            <circle cx="44" cy="42.7" r="1.3" fill="var(--mui-palette-text-primary)" />
            {happy ? (
              <path d="M36.5 46.5Q40 49.5 43.5 46.5" fill="none" stroke="var(--mui-palette-text-primary)" strokeWidth="1.5" strokeLinecap="round" />
            ) : sad ? (
              <path d="M36.5 48Q40 45.8 43.5 48" fill="none" stroke="var(--mui-palette-text-primary)" strokeWidth="1.5" strokeLinecap="round" />
            ) : (
              <path d="M37.5 47.2H42.5" stroke="var(--mui-palette-text-primary)" strokeWidth="1.5" strokeLinecap="round" />
            )}
            <path d="M35.5 51Q40 59 44.5 51Z" fill="var(--mui-palette-primary-dark)" />
          </g>
        </g>
      </g>
    </svg>
  )
}

/** Static or animated pet artwork, also used as a thumbnail in the appearance dialog. */
export function PetArt({ pet, reaction = 'idle', live = true }: { pet: PetId; reaction?: PetReaction; live?: boolean }) {
  return (
    <>
      <style>{petCss}</style>
      <Box className={live ? undefined : 'pet-static'} sx={{ width: '100%', height: '100%' }}>
        {pet === 'bison' ? <BisonArt reaction={reaction} /> : <CatArt reaction={reaction} />}
      </Box>
    </>
  )
}

/** A small animated companion on the task page; it only reacts, never gives hints. */
export default function Pet() {
  const { t } = useTranslation()
  const { enabled, pet } = usePet()
  const [reaction, setReaction] = useState<PetReaction>('idle')
  const [phrase, setPhrase] = useState<{ text: string; seq: number } | null>(null)
  const reactionRef = useRef<PetReaction>('idle')
  const timer = useRef<number | undefined>(undefined)
  const phraseTimer = useRef<number | undefined>(undefined)
  const phraseSeq = useRef(0)
  const lastPhrase = useRef<Record<PhraseKind, string>>({ praise: '', encourage: '', pending: '', click: '' })
  const petRef = useRef(pet)
  petRef.current = pet

  const applyReaction = useCallback((next: PetReaction, ms: number) => {
    window.clearTimeout(timer.current)
    reactionRef.current = next
    setReaction(next)
    if (ms > 0) {
      timer.current = window.setTimeout(() => {
        reactionRef.current = 'idle'
        setReaction('idle')
      }, ms)
    }
  }, [])

  const showPhrase = useCallback((kind: PhraseKind) => {
    const text = pickPhrase(petRef.current, kind, lastPhrase.current[kind])
    lastPhrase.current[kind] = text
    phraseSeq.current += 1
    setPhrase({ text, seq: phraseSeq.current })
    window.clearTimeout(phraseTimer.current)
    phraseTimer.current = window.setTimeout(() => setPhrase(null), 5200)
  }, [])

  useEffect(() => {
    window.clearTimeout(phraseTimer.current)
    setPhrase(null)
  }, [pet])

  useEffect(() => {
    const off = subscribePetEvents((event: PetEvent) => {
      if (event === 'type') {
        if (reactionRef.current === 'running' || reactionRef.current === 'happy' || reactionRef.current === 'sad') return
        applyReaction('typing', 700)
        return
      }
      if (event === 'run') {
        applyReaction('running', 1800)
      } else if (event === 'success') {
        applyReaction('happy', 2400)
        showPhrase('praise')
      } else if (event === 'wrong' || event === 'error') {
        applyReaction('sad', 1800)
        showPhrase('encourage')
      } else if (event === 'pending') {
        applyReaction('typing', 1800)
        showPhrase('pending')
      }
    })
    return () => {
      off()
      window.clearTimeout(timer.current)
      window.clearTimeout(phraseTimer.current)
    }
  }, [applyReaction, showPhrase])

  if (!enabled) return null
  const petMe = () => {
    applyReaction('happy', 1800)
    showPhrase('click')
  }
  return (
    <Box
      sx={{
        position: 'fixed',
        right: { xs: 10, sm: 18 },
        bottom: { xs: 10, sm: 18 },
        zIndex: 1200,
        display: 'flex',
        alignItems: 'center',
        gap: 1,
        pointerEvents: 'none',
      }}
    >
      {phrase && (
        <Box
          key={phrase.seq}
          role="status"
          aria-live="polite"
          sx={{
            position: 'relative',
            maxWidth: { xs: 195, sm: 270 },
            px: 1.25,
            py: 0.75,
            borderRadius: '12px 12px 4px 12px',
            bgcolor: 'background.paper',
            border: 1,
            borderColor: 'divider',
            boxShadow: 2,
            color: 'text.primary',
            typography: 'body2',
            lineHeight: 1.35,
            animation: `${bubbleIn} 220ms ease-out both`,
            '&::after': {
              content: '""',
              position: 'absolute',
              right: -5.5,
              top: '50%',
              width: 10,
              height: 10,
              bgcolor: 'background.paper',
              borderTop: 1,
              borderRight: 1,
              borderColor: 'divider',
              transform: 'translateY(-50%) rotate(45deg)',
            },
          }}
        >
          {phrase.text}
        </Box>
      )}
      <Tooltip title={t(`theme.pets.${pet}.name`)}>
        <Box
          component="button"
          type="button"
          aria-label={t(`theme.pets.${pet}.name`)}
          onClick={petMe}
          sx={{
            pointerEvents: 'auto',
            flexShrink: 0,
            p: 0,
            border: 0,
            bgcolor: 'transparent',
            cursor: 'pointer',
            lineHeight: 0,
            '&:focus-visible': { outline: '2px solid', outlineColor: 'primary.main', outlineOffset: 2, borderRadius: '50%' },
          }}
        >
          <Box
            sx={{
              width: { xs: 62, sm: 82 },
              height: { xs: 62, sm: 82 },
              borderRadius: '50%',
              bgcolor: 'background.paper',
              border: 1,
              borderColor: 'divider',
              boxShadow: 3,
              display: 'grid',
              placeItems: 'center',
              animation: `${float} 4s ease-in-out infinite`,
              '&:hover': { borderColor: 'primary.main' },
            }}
          >
            <Box sx={{ width: '82%', height: '82%' }}>
              <PetArt pet={pet} reaction={reaction} />
            </Box>
          </Box>
        </Box>
      </Tooltip>
    </Box>
  )
}
