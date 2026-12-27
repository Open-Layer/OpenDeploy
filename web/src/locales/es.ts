// The texts of the interface in Spanish. See en.ts.

import type { Messages } from '../i18n/messages.ts'

export const es: Messages = {
  app: {
    name: 'OpenDeploy',
    skipToContent: 'Saltar al contenido',
  },
  nav: {
    label: 'Secciones',
    open: 'Abrir el menú',
    close: 'Cerrar el menú',
    groups: {
      overview: 'General',
      docker: 'Docker',
      administration: 'Administración',
    },
    dashboard: 'Resumen',
    containers: 'Contenedores',
    images: 'Imágenes',
    volumes: 'Volúmenes',
    networks: 'Redes',
    registries: 'Registros',
    system: 'Sistema',
    users: 'Usuarios',
    settings: 'Ajustes',
  },
  theme: {
    label: 'Tema',
    light: 'Claro',
    dark: 'Oscuro',
    system: 'Igual que el sistema',
  },
  language: {
    label: 'Idioma',
  },
  dashboard: {
    title: 'Resumen',
    subtitle: 'El estado de este servidor.',
    panel: {
      title: 'Panel',
      checking: 'Comprobando',
      healthy: 'Funcionando',
      unhealthy: 'Sin funcionar',
      healthyDetail: 'La API y la base de datos responden.',
      unhealthyDetail: 'El panel no responde. Vuelve a intentarlo solo.',
    },
  },
  pending: {
    title: 'En desarrollo',
    body: 'Esta sección es parte de la versión 0.1.0 y aún no está construida.',
  },
  notFound: {
    title: 'Página no encontrada',
    body: 'Esta dirección no es una página del panel.',
    back: 'Ir al resumen',
  },
  common: {
    retry: 'Reintentar',
    loading: 'Cargando',
  },
}

export const esProblems: Record<string, string> = {
  internal: 'El panel no pudo completar la solicitud. Su registro tiene los detalles.',
  network: 'El panel no responde. Revisa tu conexión.',
  unknown: 'Algo salió mal.',
  'request.invalid': 'Algunos valores no son válidos.',
  'request.not_found': 'El panel no tiene lo que se pidió.',
  'request.cross_origin': 'El panel no acepta solicitudes iniciadas por otros sitios.',
  'health.unavailable': 'El panel no puede acceder a su base de datos.',
}
