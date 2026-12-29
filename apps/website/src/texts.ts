// The texts of the website, in its two languages. The type makes sure that the
// two have the same ones, and a test that none is empty.

export type Locale = 'en' | 'es'

const en = {
  name: 'English',
  title: 'OpenDeploy: your servers, in one panel',
  description:
    'A free and open source panel for your own servers: Docker and Podman, applications from Git, domains with certificates, backups and alerts. You install it with one command.',
  skip: 'Go to the content',
  nav: {
    label: 'Sections',
    features: 'What it does',
    install: 'Install',
    docs: 'Documentation',
    support: 'Support',
    language: 'Español',
    languageLabel: 'Español: ver esta página en español',
    star: 'OpenDeploy in GitHub: {count} star',
    stars: 'OpenDeploy in GitHub: {count} stars',
    noStars: 'OpenDeploy in GitHub',
  },
  hero: {
    title: 'Your servers, in one panel',
    lead: 'Deploy your applications on your own server, give them a domain, and know when something fails. OpenDeploy is free, open source, and all yours.',
    command: 'The command that installs it',
    copy: 'Copy',
    copied: 'Copied',
    under: 'On a server with Linux. If it has no Docker, the script installs it.',
    how: 'See what it does first',
    image: 'The dashboard of OpenDeploy: how much processor, memory and storage a server uses, and what runs in it.',
  },
  features: {
    title: 'What you can do with it',
    lead: 'From a container to a complete application, without writing commands.',
    items: [
      ['containers', 'Containers', 'Create, change and stop them. Read their logs, see what each one uses, and open a terminal in the browser.'],
      ['catalog', 'Applications ready to install', 'WordPress, Gitea, PostgreSQL and others, in one step. You can add your own templates.'],
      ['git', 'Deployments from Git', 'Choose a repository of GitHub, GitLab or Gitea, or upload a .zip. The panel builds it, and a push deploys it again.'],
      ['stacks', 'Docker Compose', 'Write or import a Compose file. If a change does not start, the previous version comes back.'],
      ['domains', 'Domains with certificate', 'Give a name to an application, and its certificate arrives and renews by itself.'],
      ['backups', 'Backups', 'Copy your data to another server, a NAS, another disk or S3, every day, and bring it back.'],
      ['alerts', 'Alerts', 'The history of each server and application, with messages by email, Telegram or a webhook.'],
      ['servers', 'Several servers', 'The panel enters them with SSH. Nothing is installed on them.'],
      ['updates', 'Updates', 'It says which images are old, and updates them when you decide it.'],
      ['agents', 'Agents of artificial intelligence', 'Claude Code, Codex and others deploy what they write, and try it in sandboxes apart from your applications.'],
      ['users', 'Users and permissions', 'Administrators, operators and viewers for each server, a second factor, and a record of what everybody did.'],
      ['podman', 'Podman too', 'With root or without it, and its pods. The panel is the same one.'],
    ],
  },
  inside: {
    title: 'How it looks',
    lead: 'In English and Spanish, light or dark, on a computer or a phone.',
    items: [
      ['containers', 'See at once what uses the server', 'The list says how much processor and memory each container uses, and puts first the ones that use more.'],
      ['stack', 'An application, in one file', 'The editor checks the file while you write, and says in which line the problem is.'],
      ['catalog', 'Install without configuring', 'The form is already filled, with passwords that nobody can guess. Choose a name and go.'],
    ],
    gallery: [
      ['git', 'A push, and it is online', 'Each push builds and deploys your application. If one fails, the previous one goes on, and you go back to any of them with a button.'],
      ['domains', 'Your names, with HTTPS', 'Which application answers at each domain, and until when its certificate is valid.'],
      ['servers', 'All your servers', 'How each one is and how busy, from the same panel.'],
      ['backups', 'Copies that make themselves', 'Choose what, when and where. The panel says when the last one was, and tells you if one fails.'],
      ['checks', 'Does your page answer?', 'The panel visits it every minute, and says how long it takes and how much of the time it answers.'],
      ['updates', 'What is old', 'Which images have a newer version. You decide when to update.'],
      ['ports', 'Which program has each port', 'And whether two applications ask for the same one.'],
      ['agents', 'Connect your agent', 'One command, and Claude Code, Codex or Cursor deploy in your server with the permissions that you give them.'],
    ],
    phone: {
      title: 'And on your phone',
      text: 'The same panel, complete. For when an alert arrives and you are not in front of your computer.',
      items: [
        ['phone-stacks', 'The applications of a server, on a phone'],
        ['phone-alerts', 'The alerts of the panel, on a phone'],
      ],
    },
    previous: 'The previous image',
    next: 'The next image',
    close: 'Close',
  },
  install: {
    title: 'Install it in three steps',
    steps: [
      ['Run the command', 'Enter your server with SSH and paste it. It takes about a minute, or some more if it has to install Docker.'],
      ['Open the panel', 'The command ends with the address of your server, as https://203.0.113.10:9700. The browser warns about the certificate, because the panel created it: go on.'],
      ['Create your user', 'The first page asks for your email and a password. Do it now: whoever opens it first becomes the owner. If nobody does it in one hour, that page closes.'],
    ],
    looks: {
      title: 'It looks before it touches',
      lead: 'The script checks the server first, and stops when something is in the way.',
      items: [
        ['Docker or Podman', 'It uses the one that you have. With none, it installs Docker with the script of Docker.'],
        ['Kubernetes or Swarm', 'It says that they are there, and never changes them. It does not install Docker over a cluster.'],
        ['The port 9700', 'If another program uses it, you choose another one.'],
        ['A panel that is already there', 'It updates it, and keeps its data.'],
      ],
      only: 'To only look, without changing anything:',
      never: 'It never changes the firewall, SSH or the users of the server.',
      read: 'Read the script',
    },
    needs: {
      title: 'What it needs',
      items: [
        'A server with Linux, with an amd64 or arm64 processor. A small one is enough: the panel uses about 20 MB of memory when nobody uses it.',
        'The TCP port 9700 open in the firewall of your provider. The ports 80 and 443, only for the domains.',
      ],
    },
  },
  security: {
    title: 'Know this before you install it',
    text: 'Whoever is an administrator of the panel has the power of root on the server, because that is what Docker gives. So the panel always uses HTTPS, has no default password, encrypts the credentials of your registries, Git and backups, and asks for a permission in each operation.',
    link: 'Read the security audit',
  },
  docs: {
    title: 'Documentation',
    lead: 'It is in English, in the repository.',
    items: [
      ['docs/first-steps.md', 'First steps', 'From an empty server to an application with a domain and a backup.'],
      ['deploy/README.md', 'Installation', 'Updates, backups of the panel, and how to go back to a version.'],
      ['docs/git.md', 'Deployments from Git', 'Connect GitHub, GitLab or Gitea.'],
      ['docs/domains.md', 'Domains', 'What to write in your DNS.'],
      ['docs/agents.md', 'Agents', 'Connect Claude Code, Codex or your editor.'],
      ['docs/api.md', 'API', 'Everything that the panel does, for your programs.'],
    ],
  },
  footer: {
    license: 'Free software, with the Apache 2.0 license.',
    by: 'A project of Open Layer',
    code: 'Source code',
    changes: 'Changes',
  },
  help: { title: 'Do you need help?', lead: 'Most problems have a short solution. If yours does not, tell us.' },
  legal: { updated: 'Last change:', contents: 'On this page', short: 'In short' },
  missing: { title: 'This page does not exist', back: 'Go to the start' },
}

export type Texts = typeof en

const es: Texts = {
  name: 'Español',
  title: 'OpenDeploy: tus servidores, en un solo panel',
  description:
    'Un panel libre y gratuito para tus propios servidores: Docker y Podman, aplicaciones desde Git, dominios con certificado, copias de seguridad y alertas. Se instala con un comando.',
  skip: 'Ir al contenido',
  nav: {
    label: 'Secciones',
    features: 'Qué hace',
    install: 'Instalar',
    docs: 'Documentación',
    support: 'Soporte',
    language: 'English',
    languageLabel: 'English: see this page in English',
    star: 'OpenDeploy en GitHub: {count} estrella',
    stars: 'OpenDeploy en GitHub: {count} estrellas',
    noStars: 'OpenDeploy en GitHub',
  },
  hero: {
    title: 'Tus servidores, en un solo panel',
    lead: 'Despliega tus aplicaciones en tu propio servidor, dales un dominio y entérate cuando algo falla. OpenDeploy es gratis, de código abierto y completamente tuyo.',
    command: 'El comando que lo instala',
    copy: 'Copiar',
    copied: 'Copiado',
    under: 'En un servidor con Linux. Si no tiene Docker, el programa lo instala.',
    how: 'Mira primero qué hace',
    image: 'El resumen de OpenDeploy: cuánto procesador, memoria y almacenamiento usa un servidor, y qué funciona en él.',
  },
  features: {
    title: 'Qué puedes hacer con él',
    lead: 'Desde un contenedor hasta una aplicación completa, sin escribir comandos.',
    items: [
      ['containers', 'Contenedores', 'Créalos, cámbialos y detenlos. Lee sus registros, mira cuánto usa cada uno y abre una terminal en el navegador.'],
      ['catalog', 'Aplicaciones listas para instalar', 'WordPress, Gitea, PostgreSQL y otras, en un paso. Puedes agregar tus propias plantillas.'],
      ['git', 'Despliegues desde Git', 'Elige un repositorio de GitHub, GitLab o Gitea, o sube un .zip. El panel lo construye, y cada push lo despliega de nuevo.'],
      ['stacks', 'Docker Compose', 'Escribe o importa un archivo de Compose. Si un cambio no arranca, vuelve la versión anterior.'],
      ['domains', 'Dominios con certificado', 'Dale un nombre a una aplicación, y su certificado llega y se renueva solo.'],
      ['backups', 'Copias de seguridad', 'Copia tus datos a otro servidor, un NAS, otro disco o S3, cada día, y recupéralos.'],
      ['alerts', 'Alertas', 'El historial de cada servidor y aplicación, con avisos por correo, Telegram o un webhook.'],
      ['servers', 'Varios servidores', 'El panel entra en ellos por SSH. No se les instala nada.'],
      ['updates', 'Actualizaciones', 'Te dice qué imágenes están desactualizadas, y las actualiza cuando tú lo decides.'],
      ['agents', 'Agentes de inteligencia artificial', 'Claude Code, Codex y otros despliegan lo que escriben, y lo prueban en sandboxes separados de tus aplicaciones.'],
      ['users', 'Usuarios y permisos', 'Administradores, operadores y lectores por servidor, segundo factor, y un registro de lo que hizo cada quien.'],
      ['podman', 'También con Podman', 'Con root o sin él, y con sus pods. El panel es el mismo.'],
    ],
  },
  inside: {
    title: 'Cómo se ve',
    lead: 'En español e inglés, claro u oscuro, en una computadora o en un teléfono.',
    items: [
      ['containers', 'Mira de un vistazo qué consume el servidor', 'La lista dice cuánto procesador y memoria usa cada contenedor, y pone primero los que más usan.'],
      ['stack', 'Una aplicación, en un archivo', 'El editor revisa el archivo mientras escribes, y te dice en qué línea está el problema.'],
      ['catalog', 'Instala sin configurar', 'El formulario ya viene lleno, con contraseñas que nadie puede adivinar. Elige un nombre y listo.'],
    ],
    gallery: [
      ['git', 'Un push, y está en línea', 'Cada push construye y despliega tu aplicación. Si uno falla, sigue el anterior, y vuelves a cualquiera de ellos con un botón.'],
      ['domains', 'Tus nombres, con HTTPS', 'Qué aplicación responde en cada dominio, y hasta cuándo vale su certificado.'],
      ['servers', 'Todos tus servidores', 'Cómo está cada uno y qué tan ocupado, desde el mismo panel.'],
      ['backups', 'Copias que se hacen solas', 'Elige qué, cuándo y dónde. El panel dice cuándo fue la última, y te avisa si una falla.'],
      ['checks', '¿Responde tu página?', 'El panel la visita cada minuto, y dice cuánto tarda y qué parte del tiempo responde.'],
      ['updates', 'Qué está desactualizado', 'Qué imágenes tienen una versión más nueva. Tú decides cuándo actualizar.'],
      ['ports', 'Qué programa tiene cada puerto', 'Y si dos aplicaciones piden el mismo.'],
      ['agents', 'Conecta tu agente', 'Un comando, y Claude Code, Codex o Cursor despliegan en tu servidor con los permisos que les des.'],
    ],
    phone: {
      title: 'Y en tu teléfono',
      text: 'El mismo panel, completo. Para cuando llega una alerta y no estás frente a tu computadora.',
      items: [
        ['phone-stacks', 'Las aplicaciones de un servidor, en un teléfono'],
        ['phone-alerts', 'Las alertas del panel, en un teléfono'],
      ],
    },
    previous: 'La imagen anterior',
    next: 'La imagen siguiente',
    close: 'Cerrar',
  },
  install: {
    title: 'Instálalo en tres pasos',
    steps: [
      ['Ejecuta el comando', 'Entra a tu servidor por SSH y pégalo. Tarda cerca de un minuto, o un poco más si tiene que instalar Docker.'],
      ['Abre el panel', 'El comando termina con la dirección de tu servidor, como https://203.0.113.10:9700. El navegador avisa del certificado, porque lo creó el panel: continúa.'],
      ['Crea tu usuario', 'La primera página pide tu correo y una contraseña. Hazlo enseguida: quien la abra primero se queda con el panel. Si nadie lo hace en una hora, esa página se cierra.'],
    ],
    looks: {
      title: 'Revisa antes de tocar',
      lead: 'El programa primero revisa el servidor, y se detiene si algo estorba.',
      items: [
        ['Docker o Podman', 'Usa el que tengas. Si no hay ninguno, instala Docker con el programa de Docker.'],
        ['Kubernetes o Swarm', 'Te dice que están ahí, y nunca los cambia. No instala Docker encima de un clúster.'],
        ['El puerto 9700', 'Si otro programa lo usa, eliges otro.'],
        ['Un panel que ya está', 'Lo actualiza, y conserva sus datos.'],
      ],
      only: 'Para solo revisar, sin cambiar nada:',
      never: 'Nunca cambia el firewall, SSH ni los usuarios del servidor.',
      read: 'Lee el programa',
    },
    needs: {
      title: 'Qué necesita',
      items: [
        'Un servidor con Linux, con procesador amd64 o arm64. Basta uno pequeño: el panel usa unos 20 MB de memoria cuando nadie lo usa.',
        'El puerto TCP 9700 abierto en el firewall de tu proveedor. Los puertos 80 y 443, solo para los dominios.',
      ],
    },
  },
  security: {
    title: 'Antes de instalarlo, ten esto en cuenta',
    text: 'Quien es administrador del panel tiene el poder de root en el servidor, porque eso es lo que da Docker. Por eso el panel siempre usa HTTPS, no tiene contraseña por defecto, cifra las credenciales de tus registros, de Git y de las copias, y pide un permiso en cada operación.',
    link: 'Lee la auditoría de seguridad',
  },
  docs: {
    title: 'Documentación',
    lead: 'Está en inglés, en el repositorio.',
    items: [
      ['docs/first-steps.md', 'Primeros pasos', 'De un servidor vacío a una aplicación con dominio y copia de seguridad.'],
      ['deploy/README.md', 'Instalación', 'Actualizaciones, copias del panel, y cómo volver a una versión.'],
      ['docs/git.md', 'Despliegues desde Git', 'Conecta GitHub, GitLab o Gitea.'],
      ['docs/domains.md', 'Dominios', 'Qué escribir en tu DNS.'],
      ['docs/agents.md', 'Agentes', 'Conecta Claude Code, Codex o tu editor.'],
      ['docs/api.md', 'API', 'Todo lo que hace el panel, para tus programas.'],
    ],
  },
  footer: {
    license: 'Software libre, con la licencia Apache 2.0.',
    by: 'Un proyecto de Open Layer',
    code: 'Código fuente',
    changes: 'Cambios',
  },
  help: { title: '¿Necesitas ayuda?', lead: 'Casi todos los problemas tienen una solución corta. Si el tuyo no, cuéntanos.' },
  legal: { updated: 'Último cambio:', contents: 'En esta página', short: 'En pocas palabras' },
  missing: { title: 'Esta página no existe', back: 'Ir al inicio' },
}

export const texts: Record<Locale, Texts> = { en, es }
