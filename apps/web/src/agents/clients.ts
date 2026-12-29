// What a person writes in each program so its agent uses the panel. The addresses
// and the names of the fields are the ones of the documentation of each program.

/** Where the panel answers the agents. */
export const agentsPath = '/mcp'

/** What takes the place of a token that nobody created yet. */
export const noToken = 'YOUR_TOKEN'

export type ClientId = 'claude' | 'codex' | 'vscode' | 'cursor' | 'another'

export const clientIds: readonly ClientId[] = ['claude', 'codex', 'vscode', 'cursor', 'another']

export interface ClientSetup {
  /** The file where the text goes. Empty for a command, and for a program without one. */
  file: string
  text: string
  /** Whether the text has the token. A program that asks for it does not. */
  hasToken: boolean
}

/** Writes how a program connects with a panel. origin is the address of the panel, without a path. */
export function setupOf(client: ClientId, origin: string, token: string): ClientSetup {
  const url = origin + agentsPath
  const bearer = `Bearer ${token}`
  switch (client) {
    case 'claude':
      return { file: '', text: `claude mcp add --transport http opendeploy ${url} --header "Authorization: ${bearer}"`, hasToken: true }
    case 'codex':
      return { file: '~/.codex/config.toml', text: `[mcp_servers.opendeploy]\nurl = "${url}"\nhttp_headers = { Authorization = "${bearer}" }`, hasToken: true }
    case 'vscode':
      return {
        file: '.vscode/mcp.json',
        text: JSON.stringify(
          {
            inputs: [{ id: 'opendeploy', type: 'promptString', description: 'Token of OpenDeploy', password: true }],
            servers: { opendeploy: { type: 'http', url, headers: { Authorization: 'Bearer ${input:opendeploy}' } } },
          },
          null,
          2,
        ),
        hasToken: false,
      }
    case 'cursor':
      return { file: '~/.cursor/mcp.json', text: JSON.stringify({ mcpServers: { opendeploy: { url, headers: { Authorization: bearer } } } }, null, 2), hasToken: true }
    case 'another':
      return { file: '', text: `${url}\nAuthorization: ${bearer}`, hasToken: true }
  }
}
