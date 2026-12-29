// What the panel needs and what it works with, in the two languages. "Tested" is only
// what the project has run, in its tests or by hand, as docs/ROADMAP.md says: a change
// there, in deploy/install.sh or in deploy/README.md also changes it here.
//
// The texts have links and code as the ones of legal.ts.

import type { Locale } from './texts.ts'

/** How sure the project is of something: it has run it, it should work, or it does not work. */
export const degrees = ['tested', 'expected', 'never'] as const
export type Degree = (typeof degrees)[number]

interface List<Item> {
  title: string
  items: readonly Item[]
}
interface Need {
  title: string
  text: string
}

export interface Requirements {
  needs: { title: string; lead: string; always: List<Need>; sometimes: List<Need> }
  fits: { title: string; lead: string } & Record<Degree, List<string>>
}

export const requirements: Record<Locale, Requirements> = {
  en: {
    needs: {
      title: 'Requirements',
      lead: 'A small server with Linux is enough. The script checks it before it changes anything.',
      always: {
        title: 'To install it',
        items: [
          { title: 'Server', text: 'Linux of 64 bits, amd64 or arm64, where you enter as root or with sudo.' },
          { title: 'Memory', text: '256 MB free. The panel uses about 20 MB when nobody uses it.' },
          { title: 'Disk', text: '50 MB, and 1 GB more if Docker has to be installed.' },
          { title: 'Docker', text: '19.03 or later with Compose, or Podman 4.4 or later. With none of them, the script installs Docker.' },
          { title: 'Port', text: 'TCP 9700, open in the firewall of your provider. You can also [enter without opening it](page:support/#tunnel).' },
          { title: 'Browser', text: 'Chrome or Edge 114, Safari 17, Firefox 128, or a newer version of them.' },
        ],
      },
      sometimes: {
        title: 'Only if you use it',
        items: [
          { title: 'Domains', text: 'A name of yours that points to the server, and the ports 80 and 443 open.' },
          { title: 'Several servers', text: 'SSH, and Docker or Podman in each one.' },
          { title: 'Deploy with each push', text: 'An address of the panel that GitHub, GitLab or Gitea can reach.' },
          { title: 'Backups', text: 'Another server with rsync, another disk, or a storage of S3.' },
        ],
      },
    },
    fits: {
      title: 'Compatibility',
      lead: 'Tested means that the project has really run it. If you use something of the second list, [tell us how it went](issues:).',
      tested: {
        title: 'Tested',
        items: [
          'Ubuntu 24.04 and 26.10, and Debian 13',
          'Processors amd64 and arm64',
          'Docker Engine 29, with Compose 5',
          'Podman 5.4, with root and without it',
          'The engines of Chrome, Firefox and Safari, also in a phone',
          'Gitea, and the public repositories of GitHub and GitLab',
          'Backups to a server with SSH or rsync, to a folder and to a server of S3',
          'Agents with the MCP protocol, over HTTP',
        ],
      },
      expected: {
        title: 'It should work',
        items: [
          'Fedora, CentOS, RHEL and other systems with Linux',
          'Docker from 19.03 on',
          'Podman from 4.4 on, or from 4.0 on in your other servers',
          'Chrome and Edge from 114 on, Safari from 17 on, and Firefox from 128 on',
          'Private repositories of GitHub and GitLab, Forgejo and Codeberg',
          'Backups to Amazon S3, Cloudflare R2, Backblaze B2 or a NAS with rsync',
          'Claude Code, Codex, Cursor and Visual Studio Code',
          'A server that has Kubernetes or Swarm, if it also has Docker',
        ],
      },
      never: {
        title: 'It does not work',
        items: [
          'Windows or macOS as the server',
          'Processors of 32 bits',
          'The Docker of snap',
          'Podman before 4.0',
          'Older browsers, and Internet Explorer',
          'Repositories of Bitbucket: upload the code in a .zip',
          'Backups to Google Drive, Dropbox or OneDrive',
          'To manage Kubernetes or Swarm from the panel',
        ],
      },
    },
  },
  es: {
    needs: {
      title: 'Requerimientos',
      lead: 'Basta un servidor pequeño con Linux. El instalador lo revisa antes de cambiar nada.',
      always: {
        title: 'Para instalarlo',
        items: [
          { title: 'Servidor', text: 'Linux de 64 bits, amd64 o arm64, donde entras como root o con sudo.' },
          { title: 'Memoria', text: '256 MB libres. El panel usa unos 20 MB cuando nadie lo usa.' },
          { title: 'Disco', text: '50 MB, y 1 GB más si hay que instalar Docker.' },
          { title: 'Docker', text: '19.03 o posterior con Compose, o Podman 4.4 o posterior. Si no hay ninguno, el instalador pone Docker.' },
          { title: 'Puerto', text: 'TCP 9700, abierto en el firewall de tu proveedor. También puedes [entrar sin abrirlo](page:support/#tunnel).' },
          { title: 'Navegador', text: 'Chrome o Edge 114, Safari 17, Firefox 128, o una versión más nueva.' },
        ],
      },
      sometimes: {
        title: 'Solo si lo usas',
        items: [
          { title: 'Dominios', text: 'Un nombre tuyo que apunte al servidor, y los puertos 80 y 443 abiertos.' },
          { title: 'Varios servidores', text: 'SSH, y Docker o Podman en cada uno.' },
          { title: 'Desplegar con cada push', text: 'Una dirección del panel a la que lleguen GitHub, GitLab o Gitea.' },
          { title: 'Copias de seguridad', text: 'Otro servidor con rsync, otro disco o un almacenamiento S3.' },
        ],
      },
    },
    fits: {
      title: 'Compatibilidad',
      lead: 'Probado quiere decir que el proyecto lo ha ejecutado de verdad. Si usas algo de la segunda lista, [cuéntanos cómo te fue](issues:).',
      tested: {
        title: 'Probado',
        items: [
          'Ubuntu 24.04 y 26.10, y Debian 13',
          'Procesadores amd64 y arm64',
          'Docker Engine 29, con Compose 5',
          'Podman 5.4, con root y sin él',
          'Los motores de Chrome, Firefox y Safari, también en el teléfono',
          'Gitea, y los repositorios públicos de GitHub y GitLab',
          'Copias a un servidor con SSH o rsync, a una carpeta y a un servidor S3',
          'Agentes con el protocolo MCP, por HTTP',
        ],
      },
      expected: {
        title: 'Debería funcionar',
        items: [
          'Fedora, CentOS, RHEL y otros sistemas con Linux',
          'Docker desde la 19.03',
          'Podman desde la 4.4, o desde la 4.0 en tus otros servidores',
          'Chrome y Edge desde la 114, Safari desde la 17 y Firefox desde la 128',
          'Repositorios privados de GitHub y GitLab, Forgejo y Codeberg',
          'Copias a Amazon S3, Cloudflare R2, Backblaze B2 o un NAS con rsync',
          'Claude Code, Codex, Cursor y Visual Studio Code',
          'Un servidor que tiene Kubernetes o Swarm, si también tiene Docker',
        ],
      },
      never: {
        title: 'No funciona',
        items: [
          'Windows o macOS como servidor',
          'Procesadores de 32 bits',
          'El Docker de snap',
          'Podman anterior a la 4.0',
          'Navegadores más viejos, e Internet Explorer',
          'Repositorios de Bitbucket: sube el código en un .zip',
          'Copias a Google Drive, Dropbox u OneDrive',
          'Administrar Kubernetes o Swarm desde el panel',
        ],
      },
    },
  },
}
