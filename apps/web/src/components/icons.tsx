// The icons of the panel, drawn for it: 24 by 24, a line of 1.75, round ends.
// They take the color of the text around them, and they are decoration: the
// control that shows one always has a text or a label.

import type { ReactNode, SVGProps } from 'react'

type IconProps = Omit<SVGProps<SVGSVGElement>, 'children'>

function icon(shape: ReactNode) {
  return function Icon({ className = 'size-5', ...props }: IconProps) {
    return (
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth={1.75}
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
        focusable="false"
        className={className}
        {...props}
      >
        {shape}
      </svg>
    )
  }
}

export const DashboardIcon = icon(
  <>
    <rect x="3.5" y="3.5" width="7" height="7" rx="1.5" />
    <rect x="13.5" y="3.5" width="7" height="7" rx="1.5" />
    <rect x="3.5" y="13.5" width="7" height="7" rx="1.5" />
    <rect x="13.5" y="13.5" width="7" height="7" rx="1.5" />
  </>,
)

export const CatalogIcon = icon(
  <>
    <path d="M4.5 9.5V18A2.5 2.5 0 0 0 7 20.5h10a2.5 2.5 0 0 0 2.5-2.5V9.5" />
    <path d="M5.4 3.5h13.2l1.9 4.6a2.8 2.8 0 0 1-5.6 0 2.8 2.8 0 0 1-5.7 0 2.8 2.8 0 0 1-5.7 0l1.9-4.6Z" />
    <path d="M9.75 20.5v-5h4.5v5" />
  </>,
)

export const StacksIcon = icon(
  <>
    <rect x="8.25" y="3.5" width="7.5" height="7.5" rx="1.5" />
    <rect x="3.5" y="13" width="7.5" height="7.5" rx="1.5" />
    <rect x="13" y="13" width="7.5" height="7.5" rx="1.5" />
  </>,
)

export const SandboxesIcon = icon(
  <>
    <path d="M4 9.5v7A2.5 2.5 0 0 0 6.5 19h11a2.5 2.5 0 0 0 2.5-2.5v-7" />
    <path d="M2.5 9.5h19" />
    <path d="M8 9.5V6.8a1.8 1.8 0 0 1 3.6 0V9.5M15 5v4.5M15 5h2.5" />
    <path d="m9 13 1.5 1.5L9 16M13 16h2" />
  </>,
)

export const ProjectsIcon = icon(<path d="M3.5 7A2.5 2.5 0 0 1 6 4.5h3.2a2 2 0 0 1 1.5.68l1.1 1.27a2 2 0 0 0 1.5.68H18A2.5 2.5 0 0 1 20.5 9.6V17a2.5 2.5 0 0 1-2.5 2.5H6A2.5 2.5 0 0 1 3.5 17V7Z" />)

export const FileIcon = icon(
  <>
    <path d="M13.5 3.5H7A1.5 1.5 0 0 0 5.5 5v14A1.5 1.5 0 0 0 7 20.5h10a1.5 1.5 0 0 0 1.5-1.5V8.5l-5-5Z" />
    <path d="M13.5 3.5v5h5" />
  </>,
)

export const ContainersIcon = icon(
  <>
    <path d="M12 3 20 7.5v9L12 21l-8-4.5v-9L12 3Z" />
    <path d="m4 7.5 8 4.5 8-4.5" />
    <path d="M12 12v9" />
  </>,
)

export const ImagesIcon = icon(
  <>
    <path d="m12 4 8 4-8 4-8-4 8-4Z" />
    <path d="m4 12 8 4 8-4" />
    <path d="m4 16 8 4 8-4" />
  </>,
)

export const PodsIcon = icon(
  <>
    <path d="M12 3.5 19.5 7.75v8.5L12 20.5l-7.5-4.25v-8.5L12 3.5Z" />
    <circle cx="9.25" cy="12" r="1.5" />
    <circle cx="14.75" cy="12" r="1.5" />
  </>,
)

export const VolumesIcon = icon(
  <>
    <ellipse cx="12" cy="6" rx="7" ry="2.75" />
    <path d="M5 6v12c0 1.5 3.1 2.75 7 2.75s7-1.25 7-2.75V6" />
    <path d="M5 12c0 1.5 3.1 2.75 7 2.75s7-1.25 7-2.75" />
  </>,
)

export const BackupsIcon = icon(
  <>
    <path d="M4.5 4.5v4.25h4.25" />
    <path d="M4.8 8.75a8.25 8.25 0 1 1-.95 4.5" />
    <path d="M12 8.25v4l2.75 1.75" />
  </>,
)

export const NetworksIcon = icon(
  <>
    <circle cx="12" cy="5" r="2.25" />
    <circle cx="5.5" cy="18" r="2.25" />
    <circle cx="18.5" cy="18" r="2.25" />
    <path d="M12 7.25v4.25" />
    <path d="M5.5 15.75V11.5h13v4.25" />
  </>,
)

export const RegistriesIcon = icon(
  <>
    <rect x="3.5" y="4" width="17" height="5" rx="1.5" />
    <path d="M5 9v9.5A1.5 1.5 0 0 0 6.5 20h11a1.5 1.5 0 0 0 1.5-1.5V9" />
    <path d="M10 13h4" />
  </>,
)

export const SystemIcon = icon(
  <>
    <rect x="6" y="6" width="12" height="12" rx="2" />
    <rect x="9.5" y="9.5" width="5" height="5" rx="0.75" />
    <path d="M9 3v3M15 3v3M9 18v3M15 18v3M3 9h3M3 15h3M18 9h3M18 15h3" />
  </>,
)

export const UsersIcon = icon(
  <>
    <circle cx="9" cy="8" r="3.25" />
    <path d="M3 19.5c0-3 2.7-5 6-5s6 2 6 5" />
    <path d="M16 5.2a3.25 3.25 0 0 1 0 5.6" />
    <path d="M17.5 14.8c2.1.6 3.5 2.3 3.5 4.7" />
  </>,
)

export const SettingsIcon = icon(
  <>
    <path d="M4 7h9M17 7h3M4 12h3M11 12h9M4 17h11M19 17h1" />
    <circle cx="15" cy="7" r="2" />
    <circle cx="9" cy="12" r="2" />
    <circle cx="17" cy="17" r="2" />
  </>,
)

export const SunIcon = icon(
  <>
    <circle cx="12" cy="12" r="4" />
    <path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4" />
  </>,
)

export const MoonIcon = icon(<path d="M20 14.5A8.5 8.5 0 0 1 9.5 4a7 7 0 1 0 10.5 10.5Z" />)

export const MonitorIcon = icon(
  <>
    <rect x="3" y="4.5" width="18" height="12" rx="2" />
    <path d="M9 20h6M12 16.5V20" />
  </>,
)

export const GlobeIcon = icon(
  <>
    <circle cx="12" cy="12" r="9" />
    <path d="M3 12h18" />
    <path d="M12 3c2.5 2.6 3.75 5.6 3.75 9S14.5 18.4 12 21c-2.5-2.6-3.75-5.6-3.75-9S9.5 5.6 12 3Z" />
  </>,
)

export const MenuIcon = icon(<path d="M4 7h16M4 12h16M4 17h16" />)

export const CloseIcon = icon(<path d="m6 6 12 12M18 6 6 18" />)

export const CheckIcon = icon(<path d="m5 12.5 4.5 4.5L19 7.5" />)

export const AlertIcon = icon(
  <>
    <path d="M12 4 21 19.5H3L12 4Z" />
    <path d="M12 10v4.5M12 17.25v.01" />
  </>,
)

export const RefreshIcon = icon(
  <>
    <path d="M20 11a8 8 0 0 0-14.2-4.5L4 8.5" />
    <path d="M4 4v4.5h4.5" />
    <path d="M4 13a8 8 0 0 0 14.2 4.5l1.8-2" />
    <path d="M20 20v-4.5h-4.5" />
  </>,
)

export const ToolsIcon = icon(
  <>
    <path d="M14.5 6.5a4 4 0 0 0-5.2 5.2L3.5 17.5l3 3 5.8-5.8a4 4 0 0 0 5.2-5.2l-2.6 2.6-2.4-.6-.6-2.4 2.6-2.6Z" />
  </>,
)

export const EyeIcon = icon(
  <>
    <path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Z" />
    <circle cx="12" cy="12" r="3" />
  </>,
)

export const EyeOffIcon = icon(
  <>
    <path d="m4 4 16 16" />
    <path d="M9.9 5.8a9.6 9.6 0 0 1 2.1-.3c6 0 9.5 6.5 9.5 6.5a17 17 0 0 1-2.6 3.4" />
    <path d="M6.2 7.3C3.8 9 2.5 12 2.5 12S6 18.5 12 18.5c1.5 0 2.9-.4 4.1-1" />
    <path d="M9.9 9.9a3 3 0 0 0 4.2 4.2" />
  </>,
)

export const ChevronDownIcon = icon(<path d="m6 9 6 6 6-6" />)

export const MoreIcon = icon(
  <>
    <circle cx="5" cy="12" r="1" fill="currentColor" />
    <circle cx="12" cy="12" r="1" fill="currentColor" />
    <circle cx="19" cy="12" r="1" fill="currentColor" />
  </>,
)

export const PlusIcon = icon(<path d="M12 5v14M5 12h14" />)

export const LogoutIcon = icon(
  <>
    <path d="M9 4H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h3" />
    <path d="m14 8 4 4-4 4" />
    <path d="M18 12H9" />
  </>,
)

export const TrashIcon = icon(
  <>
    <path d="M4 7h16" />
    <path d="M9 7V5a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2" />
    <path d="m6 7 1 12a1.5 1.5 0 0 0 1.5 1.4h7A1.5 1.5 0 0 0 17 19l1-12" />
    <path d="M10 11v5M14 11v5" />
  </>,
)

export const KeyIcon = icon(
  <>
    <circle cx="8" cy="15" r="4" />
    <path d="m10.8 12.2 8.7-8.7M16 7l2.5 2.5M13.5 9.5l2 2" />
  </>,
)

export const PencilIcon = icon(
  <>
    <path d="M4 20h4L19 9l-4-4L4 16v4Z" />
    <path d="m13.5 6.5 4 4" />
  </>,
)

export const ShieldIcon = icon(
  <>
    <path d="m12 3 7.5 3v5.5c0 4.5-3 8.2-7.5 9.5-4.5-1.3-7.5-5-7.5-9.5V6L12 3Z" />
    <path d="m9 12 2 2 4-4" />
  </>,
)

export const GaugeIcon = icon(
  <>
    <path d="M5.2 17.5a8.5 8.5 0 1 1 13.6 0" />
    <path d="m12 13 3.75-4.25" />
    <path d="M12 13v.01" />
  </>,
)

export const MemoryIcon = icon(
  <>
    <rect x="3.5" y="7" width="17" height="8.5" rx="1.5" />
    <path d="M7.5 10v2.5M11 10v2.5M14.5 10v2.5" />
    <path d="M6 15.5V18M10 15.5V18M14 15.5V18M18 15.5V18" />
  </>,
)

export const DiskIcon = icon(
  <>
    <path d="M6.4 5h11.2a1.5 1.5 0 0 1 1.45 1.1L20.5 13v4.5A1.5 1.5 0 0 1 19 19H5a1.5 1.5 0 0 1-1.5-1.5V13l1.45-6.9A1.5 1.5 0 0 1 6.4 5Z" />
    <path d="M3.5 13h17" />
    <path d="M16.75 16v.01" />
  </>,
)

export const ServerIcon = icon(
  <>
    <rect x="3.5" y="4.5" width="17" height="6.5" rx="1.5" />
    <rect x="3.5" y="13" width="17" height="6.5" rx="1.5" />
    <path d="M7 7.75v.01M7 16.25v.01" />
  </>,
)

export const ActivityIcon = icon(<path d="M3.5 12h3.75L10 5.5l4 13 2.75-6.5h3.75" />)

export const ArrowRightIcon = icon(<path d="M5 12h14M13.5 6.5 19 12l-5.5 5.5" />)

export const BroomIcon = icon(
  <>
    <path d="M19.5 4.5 13 11" />
    <path d="m10.5 9.5 4 4-1.2 1.2c-2 2-4.8 3.3-8.8 4.8l-1-1c1.5-4 2.8-6.8 4.8-8.8l2.2-.2Z" />
    <path d="m6.5 15 2.5 2.5" />
  </>,
)

export const SearchIcon = icon(
  <>
    <circle cx="11" cy="11" r="6.5" />
    <path d="m16 16 4.25 4.25" />
  </>,
)

export const CopyIcon = icon(
  <>
    <rect x="8.5" y="8.5" width="11.5" height="11.5" rx="2" />
    <path d="M15.5 8.5V6A2 2 0 0 0 13.5 4H6a2 2 0 0 0-2 2v7.5a2 2 0 0 0 2 2h2.5" />
  </>,
)

export const PlayIcon = icon(<path d="M7.5 5.2v13.6a.75.75 0 0 0 1.15.63l10.6-6.8a.75.75 0 0 0 0-1.26L8.65 4.57a.75.75 0 0 0-1.15.63Z" />)

export const StopIcon = icon(<rect x="6" y="6" width="12" height="12" rx="2" />)

export const PauseIcon = icon(<path d="M9 5.5v13M15 5.5v13" />)

export const RestartIcon = icon(
  <>
    <path d="M19.5 12a7.5 7.5 0 1 1-2.2-5.3l2.2 2.2" />
    <path d="M19.5 4.5v4.4h-4.4" />
  </>,
)

export const TerminalIcon = icon(
  <>
    <rect x="3.5" y="5" width="17" height="14" rx="2" />
    <path d="m7.5 9.5 3 2.5-3 2.5M12.5 15h4" />
  </>,
)

export const LogsIcon = icon(<path d="M5 6.5h14M5 10.5h9M5 14.5h12M5 18.5h7" />)

export const ChartIcon = icon(
  <>
    <path d="M4 4.5v13A1.5 1.5 0 0 0 5.5 19h14" />
    <path d="m7.5 14 3.5-4 3 2.5 4.5-5.5" />
  </>,
)

export const UploadIcon = icon(
  <>
    <path d="M12 15V4" />
    <path d="m7.5 8.5 4.5-4.5 4.5 4.5" />
    <path d="M4.5 16v2.5a1.5 1.5 0 0 0 1.5 1.5h12a1.5 1.5 0 0 0 1.5-1.5V16" />
  </>,
)

export const DownloadIcon = icon(
  <>
    <path d="M12 4v10.5M7.5 10.5 12 15l4.5-4.5" />
    <path d="M4.5 19h15" />
  </>,
)

export const TagIcon = icon(
  <>
    <path d="M4 11.2V5.5A1.5 1.5 0 0 1 5.5 4h5.7a1.5 1.5 0 0 1 1.06.44l7.3 7.3a1.5 1.5 0 0 1 0 2.12l-5.7 5.7a1.5 1.5 0 0 1-2.12 0l-7.3-7.3A1.5 1.5 0 0 1 4 11.2Z" />
    <path d="M8.25 8.25v.01" />
  </>,
)

export const ArrowLeftIcon = icon(<path d="M19 12H5M10.5 6.5 5 12l5.5 5.5" />)

export const LinkIcon = icon(
  <>
    <path d="M10 14a4 4 0 0 0 5.8.2l2.9-2.9a4 4 0 0 0-5.7-5.7l-1.2 1.2" />
    <path d="M14 10a4 4 0 0 0-5.8-.2l-2.9 2.9a4 4 0 0 0 5.7 5.7l1.2-1.2" />
  </>,
)

export const BellIcon = icon(
  <>
    <path d="M6 10a6 6 0 0 1 12 0c0 4.6 1.6 5.6 2 6.5H4c.4-.9 2-1.9 2-6.5Z" />
    <path d="M10 19.5a2.2 2.2 0 0 0 4 0" />
  </>,
)

export const SendIcon = icon(
  <>
    <path d="M20 4 3.5 10l6.5 4 4 6.5L20 4Z" />
    <path d="m10 14 4-4" />
  </>,
)

export const PulseIcon = icon(
  <>
    <path d="M12 19.5c-4.6-3-8-6-8-9.8A4.3 4.3 0 0 1 12 7.4a4.3 4.3 0 0 1 8 2.3c0 3.8-3.4 6.8-8 9.8Z" />
    <path d="M4.5 12.5H9l1.5-2.5 2.5 4.5 1.5-2h5" />
  </>,
)

export const AuditIcon = icon(
  <>
    <path d="M8.5 5H7a1.5 1.5 0 0 0-1.5 1.5v12A1.5 1.5 0 0 0 7 20h10a1.5 1.5 0 0 0 1.5-1.5v-12A1.5 1.5 0 0 0 17 5h-1.5" />
    <rect x="8.5" y="3.5" width="7" height="3.5" rx="1" />
    <path d="m9 13.5 2 2 4-4" />
  </>,
)

export const AgentsIcon = icon(
  <>
    <rect x="4.5" y="8" width="15" height="11.5" rx="2.5" />
    <path d="M12 8V4.5M2.5 12.5v3M21.5 12.5v3M9.5 16.5h5" />
    <path d="M9 12.2v.1M15 12.2v.1" />
  </>,
)

export const ApiIcon = icon(
  <>
    <path d="M9 4.5c-2 0-3 1-3 2.8v1.9c0 1.4-.7 2.3-2 2.8 1.3.5 2 1.4 2 2.8v1.9c0 1.8 1 2.8 3 2.8" />
    <path d="M15 4.5c2 0 3 1 3 2.8v1.9c0 1.4.7 2.3 2 2.8-1.3.5-2 1.4-2 2.8v1.9c0 1.8-1 2.8-3 2.8" />
  </>,
)

/** The mark of OpenDeploy: something that goes up from a base. */
export function Logo({ className = 'size-7' }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" aria-hidden="true" focusable="false" className={className}>
      <rect width="32" height="32" rx="8" className="fill-accent" />
      <path
        d="M9 21.5h14M16 18V8.5M11.5 13 16 8.5l4.5 4.5"
        fill="none"
        className="stroke-on-accent"
        strokeWidth={2.5}
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  )
}

export const GitIcon = icon(
  <>
    <circle cx="7" cy="6" r="2.25" />
    <circle cx="7" cy="18" r="2.25" />
    <circle cx="17" cy="8.5" r="2.25" />
    <path d="M7 8.25v7.5M17 10.75c0 5-10 1.75-10 5" />
  </>,
)
