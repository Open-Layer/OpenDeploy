// The texts of the interface in English, the base language. Every other
// language has the same keys: the types and a test check it.
//
// A text can have values between braces, as {name}. A text that depends on a
// number has two forms, "one" and "other", and receives {count}.

export const en = {
  app: {
    name: 'OpenDeploy',
    skipToContent: 'Skip to the content',
  },
  nav: {
    label: 'Sections',
    open: 'Open the menu',
    close: 'Close the menu',
    groups: {
      overview: 'Overview',
      docker: 'Docker',
      administration: 'Administration',
    },
    dashboard: 'Dashboard',
    containers: 'Containers',
    images: 'Images',
    volumes: 'Volumes',
    networks: 'Networks',
    registries: 'Registries',
    system: 'System',
    users: 'Users',
    settings: 'Settings',
  },
  theme: {
    label: 'Theme',
    light: 'Light',
    dark: 'Dark',
    system: 'Same as the system',
  },
  language: {
    label: 'Language',
  },
  dashboard: {
    title: 'Dashboard',
    subtitle: 'The state of this server.',
    panel: {
      title: 'Panel',
      checking: 'Checking',
      healthy: 'Working',
      unhealthy: 'Not working',
      healthyDetail: 'The API and the database answer.',
      unhealthyDetail: 'The panel does not answer. It tries again by itself.',
    },
  },
  pending: {
    title: 'In development',
    body: 'This section is part of version 0.1.0 and is not built yet.',
  },
  notFound: {
    title: 'Page not found',
    body: 'This address is not a page of the panel.',
    back: 'Go to the dashboard',
  },
  common: {
    retry: 'Try again',
    loading: 'Loading',
  },
}

// The messages of the errors of the API, by their code. The API explains
// each error in English, and the interface shows these texts instead.
export const enProblems: Record<string, string> = {
  internal: 'The panel could not complete the request. Its log has the details.',
  network: 'The panel does not answer. Check your connection.',
  unknown: 'Something went wrong.',
  'request.invalid': 'Some values are not valid.',
  'request.not_found': 'The panel does not have what was asked.',
  'request.cross_origin': 'The panel does not accept requests that other sites start.',
  'health.unavailable': 'The panel cannot reach its database.',
}
