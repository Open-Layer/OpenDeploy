// The texts of the pages of privacy and terms, in the two languages. They say what
// the panel does: a change of what it keeps, or of where it connects, changes them.
//
// In a text, `code` is code, and [words](address) is a link. "page:" is the start of
// the website in that language, and "repo:" a file of the repository.

import type { Locale } from './texts.ts'

/** A paragraph, or a list. */
export type Block = string | readonly string[]

export interface Section {
  /** The name of its address, which is the same one in the two languages. */
  id: string
  title: string
  body: readonly Block[]
}

export interface Document {
  title: string
  description: string
  lead: string
  /** The three things to know for who does not read the rest. */
  short: readonly string[]
  sections: readonly Section[]
}

export const legal = ['privacy', 'terms'] as const
export type Legal = (typeof legal)[number]

/** When somebody changed the texts for the last time. */
export const updated = '2026-12-28'

const en: Record<Legal, Document> = {
  privacy: {
    title: 'Privacy',
    description: 'What OpenDeploy keeps, where, and for how long. The panel runs on your server and sends us nothing.',
    lead: 'OpenDeploy runs on your server, and what it knows stays there. We do not receive it, and we cannot see it.',
    short: [
      'The panel sends us nothing: no statistics, no errors, and not even the question of whether there is a new version.',
      'This website has no cookies, no analytics and no forms.',
      'The panel only connects to other places for what you ask of it.',
    ],
    sections: [
      {
        id: 'who',
        title: 'Who we are',
        body: ['OpenDeploy is a free software project of Open Layer, whose copyright belongs to Grupo EFE, S.A. For anything about this page, write to [admin@grupoefe.net](mailto:admin@grupoefe.net).'],
      },
      {
        id: 'website',
        title: 'This website',
        body: [
          'It asks nothing from other places while you read it: the letters, the images and the number of stars are part of the page.',
          'GitHub serves it, and [it keeps the IP address of who visits it](https://docs.github.com/en/pages/getting-started-with-github-pages/what-is-github-pages#data-collection), for security. We do not receive it. What GitHub does with it is in [its privacy statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement).',
        ],
      },
      {
        id: 'keeps',
        title: 'What the panel keeps on your server',
        body: [
          'Everything is in the volume `opendeploy_data` of your server:',
          [
            'The email and the name of each user, their role, their language and their theme. Of the password, only a hash that does not give it back.',
            'The open sessions, with the IP address and the browser of each one. They end after 12 hours without use, and after 7 days in any case.',
            'The audit log: who did what, when and from which IP address. It stays for a year, and never has passwords or tokens.',
            'How much your servers and containers use, for 30 days, and the alerts, for 90.',
            'The files and the variables of your applications, the last lines of each build, and the code that you upload.',
            'The credentials of your registries, of Git, of the backups and of the notifications.',
          ],
          'The log of the panel says who enters and from which IP address, and who tried it. The proxy of the domains does not write a list of the visits. When an application fails, it writes the error, with the address that somebody asked for and their IP address.',
        ],
      },
      {
        id: 'encrypted',
        title: 'What is encrypted, and what is not',
        body: [
          'The credentials, the SSH key of the panel, the keys of your certificates and the second factors are encrypted, with a key that is in the same volume.',
          'The files and the variables of your applications are plain text, and so are the backups. Whoever has a copy of the volume, or a backup, can read the passwords in them: keep them in a place that you trust.',
        ],
      },
      {
        id: 'connects',
        title: 'Where the panel connects',
        body: [
          'Only to what you use, and always from your server. Each place sees its IP address, and most of them that the program is OpenDeploy and its version:',
          [
            'The registries of your images, as Docker Hub, to download them. Once a day it also asks them whether there is a newer one.',
            'GitHub, GitLab or Gitea, when you deploy from a repository. The build of an application can download its own packages from other places.',
            'Let’s Encrypt, when you give a domain to an application. The names with a certificate are public: anybody can see them in the logs of certificates.',
            'Your email server, Telegram or your webhook, when there is an alert that you asked to receive.',
            'The places of your backups, your other servers, and the addresses that you ask it to check.',
          ],
          'Each one of those services has its own privacy policy.',
        ],
      },
      {
        id: 'installer',
        title: 'The installer',
        body: [
          'It downloads the panel from GitHub and, if your server has no Docker, it downloads Docker from its own website. When the server only knows a private address, it asks its public one to a service of Amazon, `checkip.amazonaws.com`. It sends nothing to us.',
        ],
      },
      {
        id: 'browser',
        title: 'In your browser',
        body: ['The panel keeps one cookie, which is your session, and in the storage of the browser the other half of that session, the theme and the language. There is no cookie of anybody else.'],
      },
      {
        id: 'agents',
        title: 'If you connect an agent of artificial intelligence',
        body: ['What the agent reads in the panel, as a log or the file of an application, goes to the company of that agent. Give it a token with the least that it needs.'],
      },
      {
        id: 'others',
        title: 'If other people use your panel',
        body: ['You decide who enters, and you have their data: their email, their address and what they did. The same goes for the visitors of your applications. We have no access, so it is you who answers to them.'],
      },
      {
        id: 'write',
        title: 'If you write to us',
        body: ['What you write in GitHub is public, and stays there. What you send to our email, we only use to answer you. Do not send passwords, tokens or backups: [Support](page:support/) says what we need.'],
      },
      {
        id: 'delete',
        title: 'How to delete it',
        body: ['When you delete a user, their sessions and tokens go too, and the audit log keeps what they did until the year ends. To delete everything, remove the panel with its volume, as [its guide](repo:deploy/README.md#stop-and-remove) says. The backups in other places are yours to delete.'],
      },
      {
        id: 'changes',
        title: 'Changes of this page',
        body: ['The date is at the top, and [the repository](repo:apps/website/src/legal.ts) has every previous version.'],
      },
    ],
  },
  terms: {
    title: 'Terms',
    description: 'What you can do with OpenDeploy, what depends on you, and what we cannot promise.',
    lead: 'OpenDeploy is free software. You can use it, change it and share it, also for your business. In exchange, there is no warranty.',
    short: [
      'It is free, and there is no paid version, account or subscription.',
      'You run it on your servers, so their security, their backups and what you publish depend on you.',
      'The license is the one that counts. This page explains it, and takes nothing from it.',
    ],
    sections: [
      {
        id: 'what',
        title: 'What it is',
        body: [
          'OpenDeploy is a program that you install on your own server. It is not a service: we do not host your applications, we have no access to your server, and we cannot stop, recover or see what runs on it.',
        ],
      },
      {
        id: 'license',
        title: 'The license',
        body: [
          'It is the [Apache License 2.0](repo:LICENSE). In short, you can:',
          ['Use it for anything, also commercial.', 'Change it, and keep your changes to yourself.', 'Share it, changed or not, with the license and its notices, and saying what you changed.'],
          'The license does not give the names nor the logos of OpenDeploy, Open Layer or Grupo EFE. You can say that you use OpenDeploy, or that yours comes from it, but not that yours is ours. The software of others that it includes has its own licenses, [which are here](repo:THIRD_PARTY_NOTICES.txt).',
        ],
      },
      {
        id: 'you',
        title: 'What depends on you',
        body: [
          [
            'Who enters the panel. An administrator has the power of root on the server.',
            'Your backups, and trying that they come back.',
            'Updating the panel, the system of the server and your applications.',
            'What you publish with it, the laws that apply to it, and the data of who uses it.',
            'The terms of what you connect: Docker, GitHub, Let’s Encrypt, Telegram, your provider and the applications of the catalog, which belong to others.',
          ],
          'Use it only on servers that are yours, or where you have permission.',
        ],
      },
      {
        id: 'promise',
        title: 'What we cannot promise',
        body: [
          'That it has no errors, that it works on every server, or that we will solve a problem in a certain time. The people of the project answer when they can.',
          'We try that version 1 does not break what you have: a program that uses the API of 1.0 works with every 1.x. If the panel had to change in a way that breaks something, it would be in version 2.',
        ],
      },
      {
        id: 'warranty',
        title: 'Warranty and responsibility',
        body: [
          'The program is delivered as it is, without warranties of any kind. As far as the law allows, neither Grupo EFE, S.A. nor who contributes to the project answers for the damages of using it, or of not being able to: lost data, applications that stop, or others.',
          'The complete text is in the sections 7 and 8 of the license, and it is the one that applies.',
        ],
      },
      {
        id: 'stop',
        title: 'When you stop using it',
        body: ['Your applications do not depend on the panel: they are containers of Docker, and they go on without it. [Its guide](repo:deploy/README.md#stop-and-remove) says how to remove it, and nobody has to be told.'],
      },
      {
        id: 'contribute',
        title: 'If you contribute',
        body: ['What you send to the project has the same license, unless you say otherwise when you send it. Send only what is yours, or what its license lets you share.'],
      },
      {
        id: 'privacy',
        title: 'Your data',
        body: ['We do not receive it. [Privacy](page:privacy/) says what the panel keeps, and where.'],
      },
      {
        id: 'changes',
        title: 'Changes of this page',
        body: ['The date is at the top, and [the repository](repo:apps/website/src/legal.ts) has every previous version. A version that you already have keeps the license with which it came.'],
      },
    ],
  },
}

const es: Record<Legal, Document> = {
  privacy: {
    title: 'Privacidad',
    description: 'Qué guarda OpenDeploy, dónde y por cuánto tiempo. El panel funciona en tu servidor y no nos envía nada.',
    lead: 'OpenDeploy funciona en tu servidor, y lo que sabe se queda ahí. Nosotros no lo recibimos ni podemos verlo.',
    short: [
      'El panel no nos envía nada: ni estadísticas, ni errores, ni siquiera pregunta si hay una versión nueva.',
      'Este sitio no tiene cookies, ni analíticas, ni formularios.',
      'El panel solo se conecta a otros lugares para lo que tú le pides.',
    ],
    sections: [
      {
        id: 'who',
        title: 'Quiénes somos',
        body: ['OpenDeploy es un proyecto de software libre de Open Layer, y sus derechos de autor son de Grupo EFE, S.A. Para cualquier cosa sobre esta página, escribe a [admin@grupoefe.net](mailto:admin@grupoefe.net).'],
      },
      {
        id: 'website',
        title: 'Este sitio',
        body: [
          'No pide nada a otros lugares mientras lo lees: las letras, las imágenes y el número de estrellas son parte de la página.',
          'Lo publica GitHub, que [guarda la dirección IP de quien lo visita](https://docs.github.com/es/pages/getting-started-with-github-pages/what-is-github-pages#data-collection), por seguridad. Nosotros no la recibimos. Lo que GitHub hace con ella está en [su declaración de privacidad](https://docs.github.com/es/site-policy/privacy-policies/github-general-privacy-statement).',
        ],
      },
      {
        id: 'keeps',
        title: 'Qué guarda el panel en tu servidor',
        body: [
          'Todo está en el volumen `opendeploy_data` de tu servidor:',
          [
            'El correo y el nombre de cada usuario, su rol, su idioma y su tema. De la contraseña, solo un resumen del que no se puede recuperar.',
            'Las sesiones abiertas, con la dirección IP y el navegador de cada una. Terminan tras 12 horas sin uso, y a los 7 días en cualquier caso.',
            'La auditoría: quién hizo qué, cuándo y desde qué dirección IP. Se conserva un año, y nunca tiene contraseñas ni claves.',
            'Cuánto usan tus servidores y contenedores, durante 30 días, y las alertas, durante 90.',
            'Los archivos y las variables de tus aplicaciones, las últimas líneas de cada construcción, y el código que subes.',
            'Las credenciales de tus registros, de Git, de las copias de seguridad y de los avisos.',
          ],
          'El log del panel dice quién entra y desde qué dirección IP, y quién lo intentó. El proxy de los dominios no escribe una lista de las visitas. Cuando una aplicación falla, escribe el error, con la dirección que alguien pidió y su dirección IP.',
        ],
      },
      {
        id: 'encrypted',
        title: 'Qué está cifrado y qué no',
        body: [
          'Las credenciales, la clave SSH del panel, las claves de tus certificados y los segundos factores están cifrados, con una clave que está en el mismo volumen.',
          'Los archivos y las variables de tus aplicaciones son texto sin cifrar, y las copias de seguridad también. Quien tenga una copia del volumen, o una copia de seguridad, puede leer las contraseñas que haya en ellas: guárdalas en un lugar de confianza.',
        ],
      },
      {
        id: 'connects',
        title: 'A dónde se conecta el panel',
        body: [
          'Solo a lo que tú usas, y siempre desde tu servidor. Cada lugar ve su dirección IP, y la mayoría también que el programa es OpenDeploy y su versión:',
          [
            'Los registros de tus imágenes, como Docker Hub, para descargarlas. Una vez al día también les pregunta si hay una más nueva.',
            'GitHub, GitLab o Gitea, cuando despliegas desde un repositorio. La construcción de una aplicación puede descargar sus propios paquetes de otros lugares.',
            'Let’s Encrypt, cuando le das un dominio a una aplicación. Los nombres con certificado son públicos: cualquiera puede verlos en los registros de certificados.',
            'Tu servidor de correo, Telegram o tu webhook, cuando hay una alerta que pediste recibir.',
            'Los destinos de tus copias, tus otros servidores, y las direcciones que le pides comprobar.',
          ],
          'Cada uno de esos servicios tiene su propia política de privacidad.',
        ],
      },
      {
        id: 'installer',
        title: 'El instalador',
        body: [
          'Descarga el panel de GitHub y, si tu servidor no tiene Docker, descarga Docker de su propio sitio. Cuando el servidor solo conoce una dirección privada, le pregunta la pública a un servicio de Amazon, `checkip.amazonaws.com`. A nosotros no nos envía nada.',
        ],
      },
      {
        id: 'browser',
        title: 'En tu navegador',
        body: ['El panel guarda una cookie, que es tu sesión, y en el almacenamiento del navegador la otra mitad de esa sesión, el tema y el idioma. No hay cookies de nadie más.'],
      },
      {
        id: 'agents',
        title: 'Si conectas un agente de inteligencia artificial',
        body: ['Lo que el agente lee en el panel, como un log o el archivo de una aplicación, llega a la empresa de ese agente. Dale una clave con lo mínimo que necesite.'],
      },
      {
        id: 'others',
        title: 'Si otras personas usan tu panel',
        body: ['Tú decides quién entra, y tú tienes sus datos: su correo, su dirección y lo que hicieron. Lo mismo pasa con los visitantes de tus aplicaciones. Nosotros no tenemos acceso, así que quien responde ante ellos eres tú.'],
      },
      {
        id: 'write',
        title: 'Si nos escribes',
        body: ['Lo que escribes en GitHub es público, y se queda ahí. Lo que envías a nuestro correo solo lo usamos para responderte. No envíes contraseñas, claves ni copias de seguridad: [Soporte](page:support/) dice lo que necesitamos.'],
      },
      {
        id: 'delete',
        title: 'Cómo borrarlo',
        body: ['Cuando eliminas a un usuario, sus sesiones y claves también se van, y la auditoría conserva lo que hizo hasta que pase el año. Para borrarlo todo, quita el panel con su volumen, como dice [su guía](repo:deploy/README.md#stop-and-remove), en inglés. Las copias que están en otros lugares las borras tú.'],
      },
      {
        id: 'changes',
        title: 'Cambios de esta página',
        body: ['La fecha está arriba, y [el repositorio](repo:apps/website/src/legal.ts) tiene todas las versiones anteriores.'],
      },
    ],
  },
  terms: {
    title: 'Términos',
    description: 'Qué puedes hacer con OpenDeploy, qué depende de ti y qué no podemos prometer.',
    lead: 'OpenDeploy es software libre. Puedes usarlo, cambiarlo y compartirlo, también en tu negocio. A cambio, no tiene garantía.',
    short: [
      'Es gratis, y no hay versión de pago, cuenta ni suscripción.',
      'Funciona en tus servidores, así que su seguridad, sus copias y lo que publicas dependen de ti.',
      'La licencia es la que cuenta. Esta página la explica, y no le quita nada.',
    ],
    sections: [
      {
        id: 'what',
        title: 'Qué es',
        body: [
          'OpenDeploy es un programa que instalas en tu propio servidor. No es un servicio: no alojamos tus aplicaciones, no tenemos acceso a tu servidor, y no podemos detener, recuperar ni ver lo que funciona en él.',
        ],
      },
      {
        id: 'license',
        title: 'La licencia',
        body: [
          'Es la [licencia Apache 2.0](repo:LICENSE), en inglés. En resumen, puedes:',
          ['Usarlo para lo que quieras, también con fines comerciales.', 'Cambiarlo, y quedarte los cambios para ti.', 'Compartirlo, cambiado o no, con la licencia y sus avisos, y diciendo qué cambiaste.'],
          'La licencia no da los nombres ni los logotipos de OpenDeploy, Open Layer o Grupo EFE. Puedes decir que usas OpenDeploy, o que el tuyo viene de él, pero no que el tuyo es nuestro. El software de otros que incluye tiene sus propias licencias, [que están aquí](repo:THIRD_PARTY_NOTICES.txt).',
        ],
      },
      {
        id: 'you',
        title: 'Qué depende de ti',
        body: [
          [
            'Quién entra al panel. Un administrador tiene el poder de root en el servidor.',
            'Tus copias de seguridad, y probar que se pueden recuperar.',
            'Actualizar el panel, el sistema del servidor y tus aplicaciones.',
            'Lo que publicas con él, las leyes que se le aplican, y los datos de quien lo usa.',
            'Los términos de lo que conectas: Docker, GitHub, Let’s Encrypt, Telegram, tu proveedor y las aplicaciones del catálogo, que son de otros.',
          ],
          'Úsalo solo en servidores que sean tuyos, o donde tengas permiso.',
        ],
      },
      {
        id: 'promise',
        title: 'Qué no podemos prometer',
        body: [
          'Que no tenga errores, que funcione en cualquier servidor, o que resolvamos un problema en un tiempo determinado. Las personas del proyecto responden cuando pueden.',
          'Intentamos que la versión 1 no rompa lo que tienes: un programa que usa la API de la 1.0 funciona con todas las 1.x. Si el panel tuviera que cambiar de una forma que rompa algo, sería en la versión 2.',
        ],
      },
      {
        id: 'warranty',
        title: 'Garantía y responsabilidad',
        body: [
          'El programa se entrega tal como está, sin garantías de ningún tipo. Hasta donde la ley lo permite, ni Grupo EFE, S.A. ni quienes contribuyen al proyecto responden por los daños de usarlo, o de no poder usarlo: datos perdidos, aplicaciones que se detienen, u otros.',
          'El texto completo está en las secciones 7 y 8 de la licencia, y es el que se aplica.',
        ],
      },
      {
        id: 'stop',
        title: 'Cuando dejas de usarlo',
        body: ['Tus aplicaciones no dependen del panel: son contenedores de Docker, y siguen sin él. [Su guía](repo:deploy/README.md#stop-and-remove), en inglés, dice cómo quitarlo, y no hay que avisar a nadie.'],
      },
      {
        id: 'contribute',
        title: 'Si contribuyes',
        body: ['Lo que envías al proyecto tiene la misma licencia, salvo que digas otra cosa al enviarlo. Envía solo lo que sea tuyo, o lo que su licencia te deje compartir.'],
      },
      {
        id: 'privacy',
        title: 'Tus datos',
        body: ['No los recibimos. [Privacidad](page:privacy/) dice qué guarda el panel, y dónde.'],
      },
      {
        id: 'changes',
        title: 'Cambios de esta página',
        body: ['La fecha está arriba, y [el repositorio](repo:apps/website/src/legal.ts) tiene todas las versiones anteriores. Una versión que ya tienes conserva la licencia con la que llegó.'],
      },
    ],
  },
}

export const documents: Record<Locale, Record<Legal, Document>> = { en, es }
