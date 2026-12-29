// The texts of the page of support, in the two languages. What to do in each problem
// comes from the guides of the repository: a change there also changes it here.
//
// The texts have links and code as the ones of legal.ts.

import type { Block } from './legal.ts'
import type { Locale } from './texts.ts'

/** What the administrators run on the server. The email is of whoever forgot the password. */
export const commands = {
  restart: 'sudo docker compose -p opendeploy restart',
  state: 'sudo docker compose -p opendeploy ps',
  log: 'sudo docker compose -p opendeploy logs --tail 50',
  password: 'sudo docker compose -p opendeploy exec opendeploy /opendeploy admin reset-password EMAIL',
  tunnel: 'ssh -N -L 9700:127.0.0.1:9700 user@server',
} as const
export type Command = keyof typeof commands

export interface Problem {
  id: string
  title: string
  body: readonly Block[]
  command?: Command
  /** What goes after the command. */
  after?: string
}

interface List {
  title: string
  items: readonly string[]
}

export interface Support {
  title: string
  description: string
  lead: string
  /** Where to go: "#problems" is a part of this page, and "issues:" the place of the problems in GitHub. */
  ways: readonly { icon: string; title: string; text: string; link: string; to: string }[]
  problems: { title: string; lead: string; groups: readonly { title: string; items: readonly Problem[] }[] }
  podman: string
  tell: { title: string; lead: string; send: List; never: List }
  who: { title: string; text: string }
  guides: { title: string; lead: string }
}

const en: Support = {
  title: 'Support',
  description: 'The most common problems of OpenDeploy and how to solve them, how to report one, and how to tell us about a security problem.',
  lead: 'Most problems have a short solution, and it is here. If yours is not, tell us.',
  ways: [
    { icon: 'help', title: 'Solve it now', text: 'What goes wrong most often, and what to do.', link: 'See the common problems', to: '#problems' },
    { icon: 'report', title: 'Report a problem or an idea', text: 'In GitHub, where everybody sees the answer. It needs a free account.', link: 'Write in GitHub', to: 'issues:' },
    { icon: 'users', title: 'A security problem', text: 'Do not publish it: write to us in private, and we fix it before telling it.', link: 'admin@grupoefe.net', to: 'mailto:admin@grupoefe.net' },
  ],
  problems: {
    title: 'Common problems',
    lead: 'Open the one that looks like yours.',
    groups: [
      {
        title: 'Install and enter',
        items: [
          { id: 'certificate', title: 'The browser says that the connection is not private', body: ['It is normal the first time: the panel creates its own certificate, and no authority signed it. Choose the advanced options, and go on.', 'So that it stops, [give a domain to the panel](repo:docs/domains.md#a-domain-for-the-panel).'] },
          { id: 'no-answer', title: 'The page of the panel does not open', body: ['Write `https://`, and the port: `https://your-server:9700`. Then look at the firewall of your provider, in its website: it has to let in the TCP port 9700.', 'On the server, this says whether the panel is running:'], command: 'state', after: 'If you installed it with `--bind 127.0.0.1`, it only answers through a tunnel. See “Enter without opening the port”.' },
          { id: 'setup-closed', title: 'It says that the setup is closed', body: ['Nobody created the first user in one hour, and the panel closed that page so that a stranger does not do it. Restart it on the server, and you have another hour:'], command: 'restart' },
          { id: 'password', title: 'I forgot the password, or lost the second factor', body: ['Another administrator can give you a new one in **Users**. If there is nobody else, run this on the server with your email:'], command: 'password', after: 'It writes a new password, and turns off the second factor of that user.' },
          { id: 'tunnel', title: 'Enter without opening the port', body: ['Install it with `--bind 127.0.0.1`. Then run this on your computer, with your user and your server, and open `https://localhost:9700`:'], command: 'tunnel' },
          { id: 'installer', title: 'The installer stopped', body: ['When it finds something in the way, it says what it is and changes nothing. The most common ones:', ['Another program uses the port 9700. Choose another one, with `--port 9800` at the end of the command.', 'Docker comes from snap, or has no Compose plugin. Install the one of [its website](https://docs.docker.com/engine/install/).', 'There is a Kubernetes and no Docker. Use another server: installing Docker there could break it.']] },
        ],
      },
      {
        title: 'Domains and applications',
        items: [
          { id: 'no-certificate', title: 'The certificate of a domain does not arrive', body: ['The card of the domain says why. Almost always it is one of these:', ['The `A` record of the domain does not have the address of this server. A new one can take some minutes.', 'The ports 80 and 443 are closed in the firewall of the provider.', 'A service in front, as a CDN, answers in the place of your server.'], 'The panel tries again by itself.'] },
          { id: 'bad-gateway', title: 'The domain answers with an error 502 or 503', body: ['The domain works, and the application does not answer. Check that it is running, and that the port of the domain is the one where it listens inside of its container. It has to listen on every address, `0.0.0.0`, and not only on `127.0.0.1`.'] },
          { id: 'build', title: 'The deployment of a repository fails', body: ['Open **Deployments** in the page of the application, and its **Log**: the last lines say what failed. The previous version goes on meanwhile.', 'If it says that nothing knows how to build this code, add a `Dockerfile`, or choose the folder where the application is. If the token is not accepted, it probably expired: write another one in **Git**.'] },
          { id: 'server', title: 'Another server does not connect', body: ['The panel says the reason. If the server does not accept the key, copy the line of **SSH key**, in **Servers**, to the file `authorized_keys` of its user. [The guide](repo:docs/servers.md#what-the-panel-says-about-a-server) has every message.'] },
        ],
      },
      {
        title: 'Alerts and updates',
        items: [
          { id: 'email', title: 'The emails do not arrive', body: ['Choose **Send a test** in **Notifications**: it says what the server of email answered. Many providers block the port 25, so use the 587 with STARTTLS. Gmail and others ask for a password for applications, and not yours. If it goes out, look in the folder of spam.'] },
          { id: 'update', title: 'After an update, something does not work', body: ['Look first at what the panel says:'], command: 'log', after: 'You can [go back to the previous version](repo:deploy/README.md#go-back-to-the-previous-version) with the backup from before the update. Your applications go on meanwhile.' },
        ],
      },
    ],
  },
  podman: 'With Podman, the commands are others: [its guide](repo:deploy/README.md#install-on-podman) has them.',
  tell: {
    title: 'What to tell us',
    lead: 'With this we can answer the first time.',
    send: {
      title: 'Write',
      items: ['What you did, what you expected, and what happened.', 'The version of the panel, and the system of the server. The first command says the version.', 'What the panel says, or the last lines of its log. The second command shows them.'],
    },
    never: {
      title: 'Never send',
      items: ['Passwords, tokens or keys.', 'The file of an application with its variables, without deleting their values.', 'A backup, or the volume of the panel.', 'Addresses, names or emails that you do not want everybody to see: the log can have them.'],
    },
  },
  who: {
    title: 'Who answers',
    text: 'The people of the project, when they can, in English or Spanish. There is no paid support nor a time that we can promise. For something about the organization, write to [admin@grupoefe.net](mailto:admin@grupoefe.net).',
  },
  guides: { title: 'The guides', lead: 'They are in English, in the repository.' },
}

const es: Support = {
  title: 'Soporte',
  description: 'Los problemas más comunes de OpenDeploy y cómo resolverlos, cómo reportar uno, y cómo avisarnos de un problema de seguridad.',
  lead: 'Casi todos los problemas tienen una solución corta, y está aquí. Si el tuyo no está, cuéntanos.',
  ways: [
    { icon: 'help', title: 'Resuélvelo ahora', text: 'Lo que falla más a menudo, y qué hacer.', link: 'Ver los problemas comunes', to: '#problems' },
    { icon: 'report', title: 'Reporta un problema o una idea', text: 'En GitHub, donde todos ven la respuesta. Hace falta una cuenta gratuita.', link: 'Escribir en GitHub', to: 'issues:' },
    { icon: 'users', title: 'Un problema de seguridad', text: 'No lo publiques: escríbenos en privado, y lo arreglamos antes de contarlo.', link: 'admin@grupoefe.net', to: 'mailto:admin@grupoefe.net' },
  ],
  problems: {
    title: 'Problemas comunes',
    lead: 'Abre el que se parezca al tuyo.',
    groups: [
      {
        title: 'Instalar y entrar',
        items: [
          { id: 'certificate', title: 'El navegador dice que la conexión no es privada', body: ['Es normal la primera vez: el panel crea su propio certificado, y ninguna autoridad lo firmó. Elige las opciones avanzadas y continúa.', 'Para que deje de salir, [dale un dominio al panel](repo:docs/domains.md#a-domain-for-the-panel).'] },
          { id: 'no-answer', title: 'La página del panel no abre', body: ['Escribe `https://` y el puerto: `https://tu-servidor:9700`. Luego mira el firewall de tu proveedor, en su sitio web: tiene que dejar entrar el puerto TCP 9700.', 'En el servidor, esto dice si el panel está funcionando:'], command: 'state', after: 'Si lo instalaste con `--bind 127.0.0.1`, solo responde por un túnel. Mira «Entrar sin abrir el puerto».' },
          { id: 'setup-closed', title: 'Dice que la configuración se cerró', body: ['Nadie creó el primer usuario en una hora, y el panel cerró esa página para que no lo haga un desconocido. Reinícialo en el servidor y tendrás otra hora:'], command: 'restart' },
          { id: 'password', title: 'Olvidé la contraseña, o perdí el segundo factor', body: ['Otro administrador puede darte una nueva en **Usuarios**. Si no hay nadie más, ejecuta esto en el servidor con tu correo:'], command: 'password', after: 'Escribe una contraseña nueva, y desactiva el segundo factor de ese usuario.' },
          { id: 'tunnel', title: 'Entrar sin abrir el puerto', body: ['Instálalo con `--bind 127.0.0.1`. Después ejecuta esto en tu computadora, con tu usuario y tu servidor, y abre `https://localhost:9700`:'], command: 'tunnel' },
          { id: 'installer', title: 'El instalador se detuvo', body: ['Cuando encuentra algo que estorba, dice qué es y no cambia nada. Lo más común:', ['Otro programa usa el puerto 9700. Elige otro, con `--port 9800` al final del comando.', 'Docker viene de snap, o no tiene el complemento de Compose. Instala el de [su sitio](https://docs.docker.com/engine/install/).', 'Hay un Kubernetes y no hay Docker. Usa otro servidor: instalar Docker ahí podría romperlo.']] },
        ],
      },
      {
        title: 'Dominios y aplicaciones',
        items: [
          { id: 'no-certificate', title: 'El certificado de un dominio no llega', body: ['La tarjeta del dominio dice por qué. Casi siempre es una de estas cosas:', ['El registro `A` del dominio no tiene la dirección de este servidor. Uno nuevo puede tardar unos minutos.', 'Los puertos 80 y 443 están cerrados en el firewall del proveedor.', 'Un servicio que está delante, como una CDN, responde en lugar de tu servidor.'], 'El panel lo intenta de nuevo por sí solo.'] },
          { id: 'bad-gateway', title: 'El dominio responde con un error 502 o 503', body: ['El dominio funciona, y la aplicación no responde. Comprueba que esté en ejecución, y que el puerto del dominio sea el que usa dentro de su contenedor. Tiene que escuchar en todas las direcciones, `0.0.0.0`, y no solo en `127.0.0.1`.'] },
          { id: 'build', title: 'El despliegue de un repositorio falla', body: ['Abre **Despliegues** en la página de la aplicación, y su **Log**: las últimas líneas dicen qué falló. Mientras tanto sigue funcionando la versión anterior.', 'Si dice que nada sabe construir este código, agrega un `Dockerfile`, o elige la carpeta donde está la aplicación. Si no se acepta el token, seguramente caducó: escribe otro en **Git**.'] },
          { id: 'server', title: 'Otro servidor no se conecta', body: ['El panel dice el motivo. Si el servidor no acepta la clave, copia la línea de **Clave SSH**, en **Servidores**, al archivo `authorized_keys` de su usuario. [La guía](repo:docs/servers.md#what-the-panel-says-about-a-server), en inglés, tiene todos los mensajes.'] },
        ],
      },
      {
        title: 'Avisos y actualizaciones',
        items: [
          { id: 'email', title: 'Los correos no llegan', body: ['Elige **Enviar una prueba** en **Notificaciones**: dice qué respondió el servidor de correo. Muchos proveedores bloquean el puerto 25, así que usa el 587 con STARTTLS. Gmail y otros piden una contraseña de aplicación, y no la tuya. Si sale, mira en la carpeta de spam.'] },
          { id: 'update', title: 'Después de actualizar, algo no funciona', body: ['Mira primero qué dice el panel:'], command: 'log', after: 'Puedes [volver a la versión anterior](repo:deploy/README.md#go-back-to-the-previous-version) con la copia de antes de actualizar. Mientras tanto, tus aplicaciones siguen.' },
        ],
      },
    ],
  },
  podman: 'Con Podman los comandos son otros: están en [su guía](repo:deploy/README.md#install-on-podman), en inglés.',
  tell: {
    title: 'Qué contarnos',
    lead: 'Con esto podemos responderte a la primera.',
    send: {
      title: 'Escribe',
      items: ['Qué hiciste, qué esperabas y qué pasó.', 'La versión del panel, y el sistema del servidor. El primer comando dice la versión.', 'Lo que dice el panel, o las últimas líneas de su log. El segundo comando las muestra.'],
    },
    never: {
      title: 'Nunca envíes',
      items: ['Contraseñas, tokens ni claves.', 'El archivo de una aplicación con sus variables, sin borrar sus valores.', 'Una copia de seguridad, ni el volumen del panel.', 'Direcciones, nombres o correos que no quieras que todos vean: el log puede tenerlos.'],
    },
  },
  who: {
    title: 'Quién responde',
    text: 'Las personas del proyecto, cuando pueden, en español o en inglés. No hay soporte de pago ni un plazo que podamos prometer. Para algo sobre la organización, escribe a [admin@grupoefe.net](mailto:admin@grupoefe.net).',
  },
  guides: { title: 'Las guías', lead: 'Están en inglés, en el repositorio.' },
}

export const support: Record<Locale, Support> = { en, es }
