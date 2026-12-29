const project = 'https://github.com/Open-Layer/OpenDeploy'

/** What a version of the panel changes. */
export function newsPage(version: string): string {
  return `${project}/releases/tag/v${version}`
}

/** How to update a panel by hand. */
export const upgradeGuide = `${project}/blob/main/deploy/README.md#upgrade`
