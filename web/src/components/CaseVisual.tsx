import { useEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from 'react'
import { categories, type Category } from '../lib/api'

type Rect = [x: number, y: number, w: number, h: number, r?: number]

// Silhouettes in a 420 × 500 side view of an open tower. The front of the case
// is on the right and the rear (I/O, expansion slots) on the left; the drawing
// never mirrors, as a real case would not.
const ghosts: Record<Category, Rect[]> = {
  case: [[16, 16, 388, 468, 18]],
  motherboard: [[74, 40, 250, 300, 6]],
  cpu: [[148, 96, 54, 54, 4]],
  cooler: [[128, 74, 94, 92, 8]],
  memory: [[246, 70, 12, 116, 2], [270, 70, 12, 116, 2]],
  storage: [[128, 214, 116, 18, 3]],
  graphics: [[88, 250, 252, 56, 7]],
  power: [[36, 404, 156, 58, 7]],
}

// Direction each part travels when installed, matching how a builder fits it:
// the board slides onto its standoffs from the rear, the CPU drops into the
// socket, memory and the cooler press down from above, the M.2 drive slides
// into its slot, the graphics card comes in from the front and the PSU from the rear.
const entry: Record<Category, [number, number]> = {
  case: [0, 0], motherboard: [-36, 0], cpu: [0, -48], cooler: [0, -80],
  memory: [0, -70], storage: [44, 0], graphics: [80, 0], power: [-80, 0],
}

// How long (seconds) each part takes to go in: heavy, awkward parts are carried
// more carefully than a CPU or an M.2 drive.
const duration: Record<Category, number> = {
  case: .8, motherboard: 1, cpu: .8, cooler: 1, memory: .8, storage: .75, graphics: 1, power: 1,
}

// Delay (seconds) before each lit element wakes when the build powers on, so
// the light runs from the power button through the system instead of all at once.
const wake = { led: .15, front: .4, cooler: .6, memory: .75, graphics: .9, strip: 1.05 }

const reducedMotion = () => typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches

function Fan({ cx, cy, r, spin, delay = 0 }: { cx: number; cy: number; r: number; spin: boolean; delay?: number }) {
  const blades = [0, 51.4, 102.8, 154.2, 205.6, 257, 308.4]
  return <g className="cv-fan" style={{ '--wake': delay + 's' } as CSSProperties}>
    <circle cx={cx} cy={cy} r={r} className="cv-fan-ring" />
    <circle cx={cx} cy={cy} r={r * 0.9} className="cv-fan-glow" />
    <g className={spin ? 'cv-spin' : undefined} style={{ transformOrigin: `${cx}px ${cy}px` }}>
      {blades.map(angle => <path key={angle} className="cv-blade"
        d={`M${cx} ${cy} q ${r * 0.5} ${-r * 0.32} ${r * 0.84} ${-r * 0.1} q ${-r * 0.18} ${r * 0.28} ${-r * 0.84} ${r * 0.1} z`}
        transform={`rotate(${angle} ${cx} ${cy})`} />)}
    </g>
    {/* At full speed the blades read as a soft disc, as they do to the eye */}
    <circle cx={cx} cy={cy} r={r * 0.82} className="cv-fan-blur" />
    <circle cx={cx} cy={cy} r={r * 0.24} className="cv-hub" />
    <circle cx={cx} cy={cy} r={r * 0.1} className="cv-hub-cap" />
  </g>
}

/** A screw that turns as it is driven home. */
function Screw({ x, y, r = 3.2, delay = 0 }: { x: number; y: number; r?: number; delay?: number }) {
  return <g className="cv-screw-drive" style={{ transformOrigin: `${x}px ${y}px`, '--at': delay + 's' } as CSSProperties}>
    <circle cx={x} cy={y} r={r} className="cv-screw" />
    <path d={`M${x - r * .6} ${y} h${r * 1.2} M${x} ${y - r * .6} v${r * 1.2}`} className="cv-screw-slot" />
  </g>
}

const range = (count: number) => Array.from({ length: count }, (_, i) => i)

function bodies(complete: boolean): Record<Category, ReactNode> {
  return {
    case: <>
      <rect x="16" y="16" width="388" height="468" rx="18" className="cv-chassis" />
      {/* Top vents and feet */}
      {range(14).map(i => <rect key={i} x={70 + i * 18} y="20" width="10" height="4" rx="2" className="cv-vent" />)}
      <rect x="40" y="482" width="44" height="8" rx="3" className="cv-foot" />
      <rect x="336" y="482" width="44" height="8" rx="3" className="cv-foot" />
      <rect x="28" y="28" width="320" height="444" rx="10" className="cv-cavity" />
      {/* Rear: I/O cut-out and expansion slot covers */}
      <rect x="31" y="48" width="18" height="104" rx="2" className="cv-rear-cut" />
      {range(7).map(i => <rect key={i} x="31" y={248 + i * 18} width="18" height="12" rx="1.5" className="cv-slot-cover" />)}
      {/* Cable-management grommets behind the board */}
      {[80, 170, 260].map(y => <rect key={y} x="332" y={y} width="10" height="44" rx="5" className="cv-grommet" />)}
      <rect x="358" y="28" width="34" height="444" rx="6" className="cv-front" />
      {/* Front I/O: two USB ports and an audio jack above the intake fans */}
      {[38, 50].map(y => <rect key={y} x="369" y={y} width="12" height="6" rx="1" className="cv-usb" />)}
      <circle cx="375" cy="66" r="2.6" className="cv-usb" />
      {range(22).map(i => <circle key={i} cx={i % 2 ? 368 : 382} cy={80 + i * 13} r="1.4" className="cv-mesh" />)}
      {[110, 200, 290].map(cy => <Fan key={cy} cx={375} cy={cy} r={15} spin={complete} delay={wake.front} />)}
      <Fan cx={50} cy={196} r={17} spin={complete} delay={wake.front + .1} />
      <rect x="28" y="390" width="320" height="82" rx="6" className="cv-shroud" />
      {range(9).map(i => <rect key={i} x={210 + i * 14} y="404" width="6" height="26" rx="3" className="cv-vent" />)}
      <path d="M44 384 L330 384" className="cv-argb" style={{ '--wake': wake.strip + 's' } as CSSProperties} />
      <path d="M44 384 L330 384" className="cv-argb-flow" style={{ '--wake': wake.strip + 's' } as CSSProperties} />
      {/* Thumbscrews holding the glass side panel */}
      {[[24, 24], [396, 24], [24, 476], [396, 476]].map(([x, y]) => <circle key={x + '-' + y} cx={x} cy={y} r="3.4" className="cv-thumbscrew" />)}
      <circle cx="375" cy="440" r="13" className="cv-power-ripple" />
      <circle cx="375" cy="440" r="7" className="cv-power-btn" />
      <circle cx="375" cy="440" r="3" className="cv-power-led" />
      <circle cx="375" cy="460" r="2" className="cv-hdd-led" />
    </>,
    motherboard: <>
      <rect x="74" y="40" width="250" height="300" rx="6" className="cv-board" />
      <path className="cv-traces" d="M96 300 h70 v-30 h40 M220 320 h60 v-40 M110 196 h30 v40 h60 M300 110 v80 h-20 M96 230 h20 v50 M180 60 h80 v14 M232 200 h50 v20 M140 180 h80" />
      {/* Rear I/O shield with its ports */}
      <rect x="76" y="52" width="22" height="96" rx="2" className="cv-io" />
      {[58, 68, 78, 92, 102].map(y => <rect key={y} x="80" y={y} width="14" height="6" rx="1" className="cv-port" />)}
      {[118, 128, 138].map(y => <circle key={y} cx="87" cy={y} r="2.4" className="cv-port" />)}
      {/* VRM heatsinks with fins */}
      <rect x="126" y="60" width="88" height="16" rx="3" className="cv-vrm" />
      {range(8).map(i => <path key={i} d={`M${132 + i * 10.5} 63 v10`} className="cv-vrm-fin" />)}
      <rect x="110" y="80" width="16" height="74" rx="3" className="cv-vrm" />
      {range(6).map(i => <path key={i} d={`M113 ${86 + i * 11} h10`} className="cv-vrm-fin" />)}
      {/* 8-pin CPU power at the top edge, 24-pin at the front edge */}
      <rect x="120" y="44" width="18" height="9" rx="1.5" className="cv-atx" />
      {range(6).map(i => <circle key={i} cx={134 + i * 12} cy="86" r="2.6" className="cv-cap" />)}
      <rect x="148" y="96" width="54" height="54" rx="4" className="cv-socket" />
      <path d="M150 98 l8 0 l-8 8 z" className="cv-pin1" />
      {[246, 258, 270, 282].map(x => <rect key={x} x={x} y="70" width="8" height="116" rx="1.5" className="cv-dimm-slot" />)}
      <rect x="306" y="120" width="12" height="54" rx="2" className="cv-atx" />
      {range(6).map(i => <path key={i} d={`M309 ${125 + i * 8} h6`} className="cv-atx-pin" />)}
      <rect x="128" y="214" width="116" height="18" rx="3" className="cv-m2-slot" />
      <circle cx="240" cy="223" r="2.4" className="cv-standoff" />
      {/* Reinforced primary PCIe slot with its latch, and a second slot */}
      <rect x="108" y="271" width="200" height="9" rx="2" className="cv-pcie cv-pcie-armor" />
      <rect x="108" y="318" width="120" height="6" rx="2" className="cv-pcie" />
      <rect x="252" y="292" width="34" height="34" rx="4" className="cv-chipset" />
      <path d="M260 309 h18 M269 300 v18" className="cv-chipset-mark" />
      <circle cx="140" cy="244" r="7" className="cv-cmos" />
      {[300, 312].map(y => <rect key={y} x="296" y={y} width="20" height="8" rx="1.5" className="cv-sata" />)}
      <rect x="84" y="296" width="18" height="30" rx="2" className="cv-audio" />
      {/* Front-panel and fan headers along the bottom edge */}
      <rect x="236" y="330" width="24" height="6" rx="1" className="cv-header" />
      <rect x="196" y="330" width="12" height="6" rx="1" className="cv-header" />
    </>,
    cpu: <>
      <rect x="152" y="100" width="46" height="46" rx="3" className="cv-cpu" />
      {/* Gold contacts peek out around the heat spreader */}
      {range(5).map(i => <path key={i} d={`M${158 + i * 8} 102 v3 M${158 + i * 8} 141 v3`} className="cv-gold" />)}
      <rect x="160" y="108" width="30" height="30" rx="2" className="cv-cpu-ihs" />
      <path d="M154 102 l6 0 l-6 6 z" className="cv-pin1" />
      <text x="175" y="127" className="cv-tag" textAnchor="middle">CPU</text>
    </>,
    cooler: <>
      {/* Heat pipes leave the base and curve up through the fin stack */}
      <path d="M150 166 C 150 178 136 178 136 160 V 80" className="cv-heatpipe" />
      <path d="M200 166 C 200 178 214 178 214 160 V 80" className="cv-heatpipe" />
      <rect x="128" y="74" width="94" height="92" rx="8" className="cv-cooler" />
      {range(9).map(i => <path key={i} d={`M134 ${82 + i * 9.5} h82`} className="cv-fin" />)}
      {/* Fan frame corners with their rubber mounts */}
      {[[134, 80], [216, 80], [134, 160], [216, 160]].map(([x, y]) => <circle key={x + '-' + y} cx={x} cy={y} r="2.4" className="cv-mount" />)}
      <Fan cx={175} cy={120} r={34} spin={complete} delay={wake.cooler} />
      <rect x="128" y="74" width="94" height="6" rx="3" className="cv-cooler-cap" />
    </>,
    memory: <>
      {[246, 270].map(x => <g key={x}>
        <rect x={x} y="70" width="12" height="116" rx="2" className="cv-ram" />
        {range(5).map(i => <rect key={i} x={x + 2.5} y={92 + i * 18} width="7" height="12" rx="1" className="cv-ram-chip" />)}
        <rect x={x} y="70" width="12" height="16" rx="2" className="cv-ram-light" style={{ '--wake': wake.memory + (x === 270 ? .08 : 0) + 's' } as CSSProperties} />
        <path d={`M${x} 140 h12`} className="cv-ram-notch" />
      </g>)}
    </>,
    storage: <>
      <rect x="128" y="214" width="116" height="18" rx="3" className="cv-m2" />
      {range(8).map(i => <path key={i} d={`M${129 + i * 1.4} 217 v12`} className="cv-gold" />)}
      {[140, 170, 200].map(x => <rect key={x} x={x} y="218" width="22" height="10" rx="1.5" className="cv-chip" />)}
      <rect x="138" y="216" width="70" height="2" rx="1" className="cv-label" />
      <text x="226" y="227" className="cv-tag cv-tag-sm" textAnchor="middle">M.2</text>
    </>,
    graphics: <>
      {/* Bracket at the rear, PCIe fingers into the slot, power plug at the top edge */}
      <rect x="88" y="244" width="8" height="70" rx="2" className="cv-bracket" />
      {[256, 270, 284, 298].map(y => <rect key={y} x="89.5" y={y} width="5" height="8" rx="1" className="cv-bracket-port" />)}
      {range(6).map(i => <path key={i} d={`M${122 + i * 6} 306 v5`} className="cv-gold cv-gold-thick" />)}
      <rect x="94" y="250" width="246" height="56" rx="7" className="cv-gpu" />
      {/* Angled shroud lines, the way most cards are styled */}
      <path d="M100 255 h234 M104 300 l12 -8 M324 300 l12 -8" className="cv-backplate" />
      <rect x="292" y="244" width="26" height="8" rx="2" className="cv-power-plug" />
      {range(4).map(i => <path key={i} d={`M${296 + i * 6} 246 v4`} className="cv-plug-pin" />)}
      <path d="M100 302 h234" className="cv-argb cv-gpu-strip" style={{ '--wake': wake.graphics + 's' } as CSSProperties} />
      {[132, 192, 252].map((cx, i) => <Fan key={cx} cx={cx} cy={278} r={21} spin={complete} delay={wake.graphics + i * .08} />)}
      <text x="306" y="282" className="cv-tag" textAnchor="middle">GPU</text>
    </>,
    power: <>
      <rect x="36" y="404" width="156" height="58" rx="7" className="cv-psu" />
      {/* Rocker switch and the AC inlet face the rear */}
      <rect x="39" y="410" width="6" height="10" rx="1" className="cv-rocker" />
      <rect x="39" y="442" width="6" height="12" rx="1" className="cv-inlet" />
      {range(7).map(i => <path key={i} d={`M118 ${412 + i * 6.5} h22`} className="cv-psu-grill" />)}
      <Fan cx={80} cy={433} r={20} spin={complete} delay={wake.front} />
      <rect x="146" y="446" width="26" height="10" rx="1.5" className="cv-label" />
      {[414, 428, 442].map(y => <rect key={y} x="180" y={y} width="9" height="9" rx="1.5" className="cv-modular" />)}
      <text x="160" y="438" className="cv-tag" textAnchor="middle">PSU</text>
    </>,
  }
}

/**
 * Pieces that belong to the moment of fitting rather than to the part itself:
 * they stay put while the part travels, and play once it has seated.
 * `under` paints beneath the part, `over` on top of it.
 */
const fittings: Partial<Record<Category, { under?: ReactNode; over?: ReactNode }>> = {
  // The board is screwed onto its standoffs, one corner after another.
  motherboard: {
    over: <>{[[82, 48], [316, 48], [82, 332], [316, 332], [200, 190]].map(([x, y], i) =>
      <Screw key={x + '-' + y} x={x} y={y} delay={i * .09} />)}</>,
  },
  // A pea of thermal paste goes on the CPU before the cooler comes down on it.
  cooler: {
    under: <circle cx="175" cy="123" r="7" className="cv-paste" />,
  },
  // The retention clips at both ends of each slot snap shut over the sticks.
  memory: {
    over: <>{[246, 270].map((x, i) => <g key={x}>
      <rect x={x - 1} y="64" width="14" height="6" rx="1.5" className="cv-latch cv-latch-top" style={{ transformOrigin: `${x + 6}px 70px`, '--at': i * .07 + 's' } as CSSProperties} />
      <rect x={x - 1} y="186" width="14" height="6" rx="1.5" className="cv-latch cv-latch-bottom" style={{ transformOrigin: `${x + 6}px 186px`, '--at': i * .07 + .04 + 's' } as CSSProperties} />
    </g>)}</>,
  },
  // The M.2 drive tilts into the slot and a single screw holds it down.
  storage: { over: <Screw x={240} y={223} r={3.6} /> },
  // The PCIe latch clicks over the card's fingers; two screws fix the bracket.
  graphics: {
    over: <>
      <rect x="296" y="305" width="14" height="7" rx="2" className="cv-latch cv-pcie-latch" style={{ transformOrigin: '296px 308px' } as CSSProperties} />
      <Screw x={92} y={250} r={2.6} delay={.1} />
      <Screw x={92} y={308} r={2.6} delay={.2} />
    </>,
  },
  // Cables run from the modular ports to their sockets and plug in at the ends.
  power: {
    over: <>
      <path d="M189 418 C 300 418 337 400 337 300 V 180 C 337 160 330 150 318 147" className="cv-cable cv-cable-wide" style={{ '--at': '0s' } as CSSProperties} />
      <path d="M189 432 C 290 432 326 400 326 300 C 326 270 318 252 305 250" className="cv-cable" style={{ '--at': '.15s' } as CSSProperties} />
      <path d="M58 404 C 58 380 62 360 62 300 V 70 C 62 52 80 46 120 48" className="cv-cable cv-cable-thin" style={{ '--at': '.3s' } as CSSProperties} />
      <rect x="304" y="138" width="16" height="18" rx="2" className="cv-connector" style={{ '--at': '.75s' } as CSSProperties} />
      <rect x="296" y="242" width="18" height="10" rx="2" className="cv-connector" style={{ '--at': '.9s' } as CSSProperties} />
      <rect x="116" y="43" width="14" height="10" rx="2" className="cv-connector" style={{ '--at': '1.05s' } as CSSProperties} />
    </>,
  },
}

export type CaseVisualProps = {
  /** Installed parts, keyed by category; the value identifies the part so a swap replays the animation. */
  installed: Partial<Record<Category, string>>
  conflicts?: Category[]
  active?: Category
  label: string
  partLabel?: (category: Category, installed: boolean) => string
  /** Short visible name shown inside the active empty slot, so it is clear where the next part goes. */
  slotName?: (category: Category) => string
  /** A label pinned to a part as it goes in, naming it where it sits. */
  callout?: { category: Category; text: string }
  onSelect?: (category: Category) => void
  className?: string
}

function bounds(rects: Rect[]) {
  const x = Math.min(...rects.map(r => r[0]))
  const y = Math.min(...rects.map(r => r[1]))
  const right = Math.max(...rects.map(r => r[0] + r[2]))
  const bottom = Math.max(...rects.map(r => r[1] + r[3]))
  return { x, y, right, bottom, cx: (x + right) / 2, cy: (y + bottom) / 2 }
}

/** Keeps a part on screen briefly after it is removed so it can lift back out instead of vanishing. */
function useLeaving(installed: Partial<Record<Category, string>>) {
  const signature = categories.map(category => installed[category] ?? '').join('|')
  const previous = useRef(installed)
  const [leaving, setLeaving] = useState<Partial<Record<Category, string>>>({})

  useEffect(() => {
    const before = previous.current
    previous.current = installed
    if (reducedMotion()) return
    const gone: Partial<Record<Category, string>> = {}
    categories.forEach(category => { if (before[category] && !installed[category]) gone[category] = before[category] })
    setLeaving(current => {
      const next = { ...current, ...gone }
      categories.forEach(category => { if (installed[category]) delete next[category] })
      return Object.keys(next).length || Object.keys(current).length ? next : current
    })
  }, [signature])

  const done = (category: Category) => setLeaving(current => {
    const next = { ...current }
    delete next[category]
    return next
  })
  return { leaving, done }
}

export function CaseVisual({ installed, conflicts = [], active, label, partLabel, slotName, callout, onSelect, className }: CaseVisualProps) {
  const complete = categories.every(category => installed[category])
  const parts = bodies(complete)
  const { leaving, done } = useLeaving(installed)
  // Paint order: the case first, the cooler over the CPU, cables last.
  const order: Category[] = ['case', 'motherboard', 'cpu', 'cooler', 'memory', 'storage', 'graphics', 'power']

  function keyDown(event: KeyboardEvent<SVGGElement>, category: Category) {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      onSelect?.(category)
    }
  }

  const activeEmpty = active && !installed[active] && active !== 'case' ? active : undefined
  const hint = activeEmpty && slotName ? { ...bounds(ghosts[activeEmpty]), text: slotName(activeEmpty) } : undefined
  const tag = callout && installed[callout.category] && !complete ? { ...bounds(ghosts[callout.category]), ...callout } : undefined
  const tagWidth = tag ? tag.text.length * 6.4 + 34 : 0
  // Keep the callout above its part and inside the case's cavity.
  const tagX = tag ? Math.min(Math.max(tag.cx - tagWidth / 2, 34), 342 - tagWidth) : 0
  const tagY = tag ? Math.max(tag.y - 30, 34) : 0

  return <svg viewBox="0 0 420 500" className={['case-visual', complete && 'is-complete', className].filter(Boolean).join(' ')}
    role="group" aria-label={label}>
    <defs>
      <linearGradient id="cv-argb" x1="0" x2="1">
        <stop offset="0" stopColor="var(--argb-a)" />
        <stop offset="1" stopColor="var(--argb-b)" />
      </linearGradient>
      <linearGradient id="cv-glass" x1="0" y1="0" x2="1" y2="1">
        <stop offset="0" stopColor="#ffffff" stopOpacity=".09" />
        <stop offset=".45" stopColor="#ffffff" stopOpacity="0" />
      </linearGradient>
      <linearGradient id="cv-sheen" x1="0" x2="1">
        <stop offset="0" stopColor="#ffffff" stopOpacity="0" />
        <stop offset=".5" stopColor="#ffffff" stopOpacity=".16" />
        <stop offset="1" stopColor="#ffffff" stopOpacity="0" />
      </linearGradient>
      <radialGradient id="cv-ambient" cx=".5" cy=".55" r=".6">
        <stop offset="0" stopColor="var(--argb-b)" stopOpacity=".28" />
        <stop offset="1" stopColor="var(--argb-b)" stopOpacity="0" />
      </radialGradient>
      <clipPath id="cv-cavity-clip"><rect x="28" y="28" width="320" height="444" rx="10" /></clipPath>
    </defs>
    {order.map(category => {
      const isIn = Boolean(installed[category])
      const leavingKey = !isIn ? leaving[category] : undefined
      const interactive = Boolean(onSelect)
      const conflict = conflicts.includes(category)
      const box = bounds(ghosts[category])
      const classes = ['cv-slot', 'slot-' + category, isIn ? 'is-in' : 'is-empty',
        conflict && 'is-conflict', active === category && 'is-active'].filter(Boolean).join(' ')
      const [dx, dy] = entry[category]
      const motion = {
        '--dx': dx + 'px', '--dy': dy + 'px', '--dur': duration[category] + 's',
        '--ox': box.cx + 'px', '--oy': box.cy + 'px',
      } as CSSProperties
      const fit = fittings[category]
      return <g key={category} className={classes} style={motion}
        role={interactive ? 'button' : undefined} tabIndex={interactive ? 0 : undefined}
        aria-label={partLabel?.(category, isIn)}
        onClick={interactive ? () => onSelect?.(category) : undefined}
        onKeyDown={interactive ? event => keyDown(event, category) : undefined}>
        {ghosts[category].map(([x, y, w, h, r = 4], i) =>
          <rect key={i} x={x} y={y} width={w} height={h} rx={r} className="cv-ghost" />)}
        {isIn && fit?.under && <g key={'under-' + installed[category]} className="cv-fit cv-fit-under">{fit.under}</g>}
        {isIn && <g key={installed[category]} className="cv-body">{parts[category]}</g>}
        {isIn && fit?.over && <g key={'over-' + installed[category]} className="cv-fit">{fit.over}</g>}
        {leavingKey && <g key={'leave-' + leavingKey} className="cv-body is-leaving" aria-hidden="true"
          onAnimationEnd={event => { if (event.target === event.currentTarget) done(category) }}>
          {parts[category]}
          {fit?.over}
        </g>}
        {/* A brief light where the part seats, like the click of a latch */}
        {isIn && category !== 'case' && <g key={'seat-' + installed[category]} className="cv-seat" aria-hidden="true">
          {ghosts[category].map(([x, y, w, h, r = 4], i) =>
            <rect key={i} x={x - 2} y={y - 2} width={w + 4} height={h + 4} rx={r + 2} />)}
        </g>}
        {/* Conflicts carry a badge as well as a colour, so they read without colour vision */}
        {conflict && <g className="cv-badge" aria-hidden="true" pointerEvents="none">
          <circle cx={Math.min(box.right, 336)} cy={Math.max(box.y, 40)} r="9" />
          <path d={`M${Math.min(box.right, 336)} ${Math.max(box.y, 40) - 4.5} v5`} />
          <circle cx={Math.min(box.right, 336)} cy={Math.max(box.y, 40) + 4} r="1.2" className="cv-badge-dot" />
        </g>}
      </g>
    })}
    {hint && <g className="cv-hint" aria-hidden="true" pointerEvents="none">
      <rect x={hint.cx - (hint.text.length * 5.5 + 16)} y={hint.cy - 17} width={hint.text.length * 11 + 32} height="34" rx="17" />
      <text x={hint.cx} y={hint.cy + 6} textAnchor="middle">{hint.text}</text>
    </g>}
    {tag && <g key={tag.category + installed[tag.category]} className="cv-callout" aria-hidden="true" pointerEvents="none"
      style={{ '--dur': duration[tag.category] + 's' } as CSSProperties}>
      <path d={`M${tag.cx} ${tagY + 22} V ${Math.max(tag.y, tagY + 26)}`} className="cv-callout-line" />
      <rect x={tagX} y={tagY} width={tagWidth} height="22" rx="11" />
      <path d={`M${tagX + 11} ${tagY + 11} l3 3 l6 -6`} className="cv-callout-check" />
      <text x={tagX + 26 + (tagWidth - 34) / 2} y={tagY + 15} textAnchor="middle">{tag.text}</text>
    </g>}
    <g clipPath="url(#cv-cavity-clip)" pointerEvents="none">
      <rect x="28" y="28" width="320" height="444" fill="url(#cv-ambient)" className="cv-ambient" />
      <rect x="28" y="28" width="320" height="444" rx="10" fill="url(#cv-glass)" />
      <rect x="-80" y="-40" width="70" height="600" fill="url(#cv-sheen)" className="cv-sheen" />
    </g>
  </svg>
}
