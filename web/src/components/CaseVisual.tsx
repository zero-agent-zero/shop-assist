import type { CSSProperties, KeyboardEvent, ReactNode } from 'react'
import { categories, type Category } from '../lib/api'

type Rect = [x: number, y: number, w: number, h: number, r?: number]

// Silhouettes in a 420 × 500 side view of an open tower. The front of the case
// is on the right; the drawing never mirrors, as a real case would not.
const ghosts: Record<Category, Rect[]> = {
  case: [[16, 16, 388, 468, 18]],
  motherboard: [[74, 40, 250, 300, 6]],
  cpu: [[148, 96, 54, 54, 4]],
  cooler: [[128, 74, 94, 92, 8]],
  memory: [[246, 70, 12, 116, 2], [270, 70, 12, 116, 2]],
  storage: [[128, 214, 116, 18, 3]],
  graphics: [[94, 250, 246, 56, 7]],
  power: [[36, 404, 156, 58, 7]],
}

// Direction each part travels when installed, matching how a builder fits it.
const entry: Record<Category, [number, number]> = {
  case: [0, 0], motherboard: [-28, 0], cpu: [0, -44], cooler: [0, -70],
  memory: [0, -60], storage: [36, 0], graphics: [70, 0], power: [-70, 0],
}

function Fan({ cx, cy, r, spin }: { cx: number; cy: number; r: number; spin: boolean }) {
  const blades = [0, 72, 144, 216, 288]
  return <g className="cv-fan">
    <circle cx={cx} cy={cy} r={r} className="cv-fan-ring" />
    <g className={spin ? 'cv-spin' : undefined} style={{ transformOrigin: `${cx}px ${cy}px` }}>
      {blades.map(angle => <path key={angle} className="cv-blade"
        d={`M${cx} ${cy} q ${r * 0.55} ${-r * 0.25} ${r * 0.82} ${-r * 0.05} q ${-r * 0.2} ${r * 0.3} ${-r * 0.82} ${r * 0.05} z`}
        transform={`rotate(${angle} ${cx} ${cy})`} />)}
    </g>
    <circle cx={cx} cy={cy} r={r * 0.22} className="cv-hub" />
  </g>
}

function bodies(complete: boolean): Record<Category, ReactNode> {
  return {
    case: <>
      <rect x="16" y="16" width="388" height="468" rx="18" className="cv-chassis" />
      <rect x="28" y="28" width="320" height="444" rx="10" className="cv-cavity" />
      <rect x="358" y="28" width="34" height="444" rx="6" className="cv-front" />
      {[100, 190, 280].map(cy => <Fan key={cy} cx={375} cy={cy} r={15} spin={complete} />)}
      <Fan cx={50} cy={96} r={17} spin={complete} />
      <rect x="28" y="390" width="320" height="82" rx="6" className="cv-shroud" />
      <path d="M44 384 L330 384" className="cv-argb" />
      <circle cx="381" cy="440" r="5" className="cv-power-led" />
    </>,
    motherboard: <>
      <rect x="74" y="40" width="250" height="300" rx="6" className="cv-board" />
      <path className="cv-traces" d="M96 300 h70 v-30 h40 M220 320 h60 v-40 M110 196 h30 v40 h60 M300 110 v80 h-20 M96 230 h20 v50 M180 60 h80 v14" />
      <rect x="76" y="52" width="20" height="96" rx="2" className="cv-io" />
      <rect x="126" y="62" width="88" height="14" rx="3" className="cv-vrm" />
      <rect x="112" y="80" width="14" height="74" rx="3" className="cv-vrm" />
      <rect x="148" y="96" width="54" height="54" rx="4" className="cv-socket" />
      {[246, 258, 270, 282].map(x => <rect key={x} x={x} y="70" width="8" height="116" rx="1.5" className="cv-dimm-slot" />)}
      <rect x="108" y="272" width="200" height="7" rx="2" className="cv-pcie" />
      <rect x="252" y="292" width="34" height="34" rx="4" className="cv-chipset" />
    </>,
    cpu: <>
      <rect x="152" y="100" width="46" height="46" rx="3" className="cv-cpu" />
      <rect x="160" y="108" width="30" height="30" rx="2" className="cv-cpu-ihs" />
      <text x="175" y="127" className="cv-tag" textAnchor="middle">CPU</text>
    </>,
    cooler: <>
      <rect x="128" y="74" width="94" height="92" rx="8" className="cv-cooler" />
      {Array.from({ length: 9 }, (_, i) => <path key={i} d={`M134 ${82 + i * 9.5} h82`} className="cv-fin" />)}
      <Fan cx={175} cy={120} r={34} spin={complete} />
    </>,
    memory: <>
      {[246, 270].map(x => <g key={x}>
        <rect x={x} y="70" width="12" height="116" rx="2" className="cv-ram" />
        <rect x={x} y="70" width="12" height="14" rx="2" className="cv-ram-light" />
      </g>)}
    </>,
    storage: <>
      <rect x="128" y="214" width="116" height="18" rx="3" className="cv-m2" />
      {[140, 170, 200].map(x => <rect key={x} x={x} y="218" width="22" height="10" rx="1.5" className="cv-chip" />)}
      <text x="232" y="227" className="cv-tag cv-tag-sm" textAnchor="middle">M.2</text>
    </>,
    graphics: <>
      <rect x="94" y="250" width="246" height="56" rx="7" className="cv-gpu" />
      <path d="M100 302 h234" className="cv-argb cv-gpu-strip" />
      <Fan cx={160} cy={278} r={22} spin={complete} />
      <Fan cx={262} cy={278} r={22} spin={complete} />
      <text x="318" y="282" className="cv-tag" textAnchor="middle">GPU</text>
    </>,
    power: <>
      <rect x="36" y="404" width="156" height="58" rx="7" className="cv-psu" />
      <Fan cx={84} cy={433} r={20} spin={complete} />
      <text x="150" y="438" className="cv-tag" textAnchor="middle">PSU</text>
      <path d="M192 418 C 230 418 230 360 300 340" className="cv-cable" />
      <path d="M192 432 C 250 432 260 320 324 300" className="cv-cable" />
    </>,
  }
}

export type CaseVisualProps = {
  /** Installed parts, keyed by category; the value identifies the part so a swap replays the animation. */
  installed: Partial<Record<Category, string>>
  conflicts?: Category[]
  active?: Category
  label: string
  partLabel?: (category: Category, installed: boolean) => string
  onSelect?: (category: Category) => void
  className?: string
}

export function CaseVisual({ installed, conflicts = [], active, label, partLabel, onSelect, className }: CaseVisualProps) {
  const complete = categories.every(category => installed[category])
  const parts = bodies(complete)
  // Paint order: the case first, the cooler over the CPU, cables last.
  const order: Category[] = ['case', 'motherboard', 'cpu', 'cooler', 'memory', 'storage', 'graphics', 'power']

  function keyDown(event: KeyboardEvent<SVGGElement>, category: Category) {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault()
      onSelect?.(category)
    }
  }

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
    </defs>
    {order.map(category => {
      const isIn = Boolean(installed[category])
      const interactive = Boolean(onSelect)
      const classes = ['cv-slot', 'slot-' + category, isIn ? 'is-in' : 'is-empty',
        conflicts.includes(category) && 'is-conflict', active === category && 'is-active'].filter(Boolean).join(' ')
      const [dx, dy] = entry[category]
      return <g key={category} className={classes}
        role={interactive ? 'button' : undefined} tabIndex={interactive ? 0 : undefined}
        aria-label={partLabel?.(category, isIn)}
        onClick={interactive ? () => onSelect?.(category) : undefined}
        onKeyDown={interactive ? event => keyDown(event, category) : undefined}>
        {ghosts[category].map(([x, y, w, h, r = 4], i) =>
          <rect key={i} x={x} y={y} width={w} height={h} rx={r} className="cv-ghost" />)}
        {isIn && <g key={installed[category]} className="cv-body" style={{ '--dx': dx + 'px', '--dy': dy + 'px' } as CSSProperties}>
          {parts[category]}
        </g>}
      </g>
    })}
    <rect x="28" y="28" width="320" height="444" rx="10" fill="url(#cv-glass)" pointerEvents="none" />
  </svg>
}
