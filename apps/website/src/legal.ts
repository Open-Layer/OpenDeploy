// The texts of the pages of privacy and terms, in the two languages. They are generic
// contracts, and the guides have the details. They have to stay true: a panel that sends
// something to the project, or a website that keeps something, changes them and the date.
//
// In a text, `code` is code, and [words](address) is a link. "page:" is the start of
// the website in that language, and "repo:" a file of the repository.

import type { Locale } from './texts.ts'

/** A paragraph, or a list. */
export type Block = string | readonly string[]

export interface Clause {
  title: string
  text: string
}

export interface Document {
  title: string
  description: string
  lead: string
  /** The page numbers them. */
  clauses: readonly Clause[]
}

export const legal = ['privacy', 'terms'] as const
export type Legal = (typeof legal)[number]

/** When somebody changed the texts for the last time. */
export const updated = '2026-12-29'

const en: Record<Legal, Document> = {
  privacy: {
    title: 'Privacy policy',
    description: 'How the project OpenDeploy treats personal data, on this website and in its software.',
    lead: 'This policy explains how personal data is treated on this website and in the software OpenDeploy.',
    clauses: [
      { title: 'Who is responsible', text: 'Grupo EFE, S.A. (“we”) is responsible for this website and for the project OpenDeploy.' },
      { title: 'Information that we collect', text: 'We do not collect personal data through the software. This website uses no cookies, analytics or forms. We only receive the information that the user sends us when writing to us.' },
      { title: 'Use of the information', text: 'We use that information only to answer the user and to attend to the request.' },
      { title: 'Data in the software', text: 'OpenDeploy is installed on the servers of the user. The user controls the data that it holds, and is responsible for treating it according to the law.' },
      { title: 'Services of third parties', text: 'This website is hosted on GitHub, which [may record the IP address of its visitors](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement). The software asks GitHub once a day whether there is a new version, which shows the address of the server to GitHub. The services that the user connects to the software have their own policies.' },
      { title: 'Sharing of information', text: 'We do not sell or share personal data with third parties, unless the law requires it.' },
      { title: 'Retention', text: 'We keep the information that we receive only for the time that is necessary to attend to the request, or that the law requires.' },
      { title: 'Rights of the user', text: 'The user can ask to access, correct or delete their personal data by writing to the address of contact.' },
      { title: 'Changes', text: 'We can update this policy. The current version is the one published on this page, with its date.' },
      { title: 'Contact', text: 'For any question about this policy: [admin@grupoefe.net](mailto:admin@grupoefe.net).' },
    ],
  },
  terms: {
    title: 'Terms and conditions',
    description: 'The general conditions of use of this website and of the software OpenDeploy.',
    lead: 'These terms govern the use of this website and of the software OpenDeploy.',
    clauses: [
      { title: 'Acceptance', text: 'By using this website or the software, the user accepts these terms. Who does not agree with them should not use them.' },
      { title: 'The software', text: 'OpenDeploy is free software to manage servers and applications. The user installs it and runs it on their own servers. We do not provide hosting, nor have access to those servers.' },
      { title: 'License', text: 'The software is distributed under the [Apache License 2.0](repo:LICENSE). If these terms and the license say different things about the software, the license prevails.' },
      { title: 'Responsibilities of the user', text: 'The user is responsible for the use of the software, for the security of their servers and accounts, for their backups, for the content that they publish, and for complying with the laws that apply to them.' },
      { title: 'Services of third parties', text: 'The software can connect to services of third parties, which have their own terms. We are not responsible for those services.' },
      { title: 'Intellectual property', text: 'The names and logos of OpenDeploy, Open Layer and Grupo EFE belong to their owners. The license of the software does not grant rights over them.' },
      { title: 'No warranty', text: 'The website and the software are provided “as is”, without warranties of any kind, express or implied.' },
      { title: 'Limitation of liability', text: 'To the extent that the law allows, neither Grupo EFE, S.A. nor the contributors of the project are liable for damages that come from the use of the website or the software, or from not being able to use them, including the loss of data and the interruption of services.' },
      { title: 'Changes', text: 'We can update these terms. The current version is the one published on this page, with its date.' },
      { title: 'Applicable law', text: 'These terms are governed by the laws of the country where Grupo EFE, S.A. has its registered address.' },
      { title: 'Contact', text: 'For any question about these terms: [admin@grupoefe.net](mailto:admin@grupoefe.net).' },
    ],
  },
}

const es: Record<Legal, Document> = {
  privacy: {
    title: 'Política de privacidad',
    description: 'Cómo trata los datos personales el proyecto OpenDeploy, en este sitio y en su software.',
    lead: 'Esta política explica cómo se tratan los datos personales en este sitio y en el software OpenDeploy.',
    clauses: [
      { title: 'Responsable', text: 'Grupo EFE, S.A. («nosotros») es responsable de este sitio y del proyecto OpenDeploy.' },
      { title: 'Información que recopilamos', text: 'No recopilamos datos personales a través del software. Este sitio no usa cookies, analíticas ni formularios. Solo recibimos la información que el usuario nos envía al escribirnos.' },
      { title: 'Uso de la información', text: 'Usamos esa información únicamente para responder al usuario y atender su solicitud.' },
      { title: 'Datos en el software', text: 'OpenDeploy se instala en los servidores del usuario. El usuario controla los datos que contiene, y es responsable de tratarlos conforme a la ley.' },
      { title: 'Servicios de terceros', text: 'Este sitio está alojado en GitHub, que [puede registrar la dirección IP de sus visitantes](https://docs.github.com/es/site-policy/privacy-policies/github-general-privacy-statement). El software pregunta a GitHub una vez al día si hay una versión nueva, y así GitHub ve la dirección del servidor. Los servicios que el usuario conecta al software tienen sus propias políticas.' },
      { title: 'Divulgación de la información', text: 'No vendemos ni compartimos datos personales con terceros, salvo que la ley lo exija.' },
      { title: 'Conservación', text: 'Conservamos la información que recibimos solo durante el tiempo necesario para atender la solicitud, o el que exija la ley.' },
      { title: 'Derechos del usuario', text: 'El usuario puede solicitar el acceso, la corrección o la eliminación de sus datos personales escribiendo a la dirección de contacto.' },
      { title: 'Cambios', text: 'Podemos actualizar esta política. La versión vigente es la publicada en esta página, con su fecha.' },
      { title: 'Contacto', text: 'Para cualquier consulta sobre esta política: [admin@grupoefe.net](mailto:admin@grupoefe.net).' },
    ],
  },
  terms: {
    title: 'Términos y condiciones',
    description: 'Las condiciones generales de uso de este sitio y del software OpenDeploy.',
    lead: 'Estos términos regulan el uso de este sitio y del software OpenDeploy.',
    clauses: [
      { title: 'Aceptación', text: 'Al usar este sitio o el software, el usuario acepta estos términos. Quien no esté de acuerdo con ellos no debe usarlos.' },
      { title: 'El software', text: 'OpenDeploy es software libre para administrar servidores y aplicaciones. El usuario lo instala y lo ejecuta en sus propios servidores. Nosotros no prestamos alojamiento ni tenemos acceso a esos servidores.' },
      { title: 'Licencia', text: 'El software se distribuye con la [licencia Apache 2.0](repo:LICENSE). Si estos términos y la licencia dicen cosas distintas sobre el software, prevalece la licencia.' },
      { title: 'Responsabilidades del usuario', text: 'El usuario es responsable del uso del software, de la seguridad de sus servidores y cuentas, de sus copias de seguridad, del contenido que publica y de cumplir las leyes que le correspondan.' },
      { title: 'Servicios de terceros', text: 'El software puede conectarse a servicios de terceros, que tienen sus propios términos. No somos responsables de esos servicios.' },
      { title: 'Propiedad intelectual', text: 'Los nombres y logotipos de OpenDeploy, Open Layer y Grupo EFE pertenecen a sus titulares. La licencia del software no otorga derechos sobre ellos.' },
      { title: 'Ausencia de garantías', text: 'El sitio y el software se ofrecen «tal como están», sin garantías de ningún tipo, expresas o implícitas.' },
      { title: 'Limitación de responsabilidad', text: 'En la medida en que la ley lo permita, ni Grupo EFE, S.A. ni los colaboradores del proyecto responden por los daños derivados del uso del sitio o del software, o de la imposibilidad de usarlos, incluidas la pérdida de datos y la interrupción de servicios.' },
      { title: 'Cambios', text: 'Podemos actualizar estos términos. La versión vigente es la publicada en esta página, con su fecha.' },
      { title: 'Ley aplicable', text: 'Estos términos se rigen por las leyes del país donde Grupo EFE, S.A. tiene su domicilio legal.' },
      { title: 'Contacto', text: 'Para cualquier consulta sobre estos términos: [admin@grupoefe.net](mailto:admin@grupoefe.net).' },
    ],
  },
}

export const documents: Record<Locale, Record<Legal, Document>> = { en, es }
