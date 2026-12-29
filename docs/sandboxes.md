# Sandboxes

A sandbox is a container to try code: a script that somebody sent you, the tests of a project, or what an agent of artificial intelligence just wrote. It has its own limits, it reaches none of your applications, and it ends by itself. The decision and its reasons are in [ADR 0022](adr/0022-sandboxes.md).

## What each role can do

| Action | Administrator | Operator | Viewer | A token that is only for sandboxes |
|---|---|---|---|---|
| Open one from the list of images | Yes | Yes | No | Yes |
| Open one from another image, or with a port | Yes | Yes | No | No |
| Work in the ones of others | Yes | Yes | No | No |

## Open one

In **Sandboxes**, choose **New sandbox**. Every field has an answer already: Python, one processor, 512 MB, 30 minutes and no network.

| Field | What it means |
|---|---|
| **Image** | Python, Node.js, Go, or Debian with or without Git. Another one needs the programs `sh`, `sleep` and `timeout` |
| **Minutes** | When they end, the sandbox disappears with its files, also if the panel is stopped |
| **Network** | Without it, the code cannot send anything to anybody. With Internet it can download packages, and it also reaches the private network of the server |
| **Port to open** | Where your program listens. The server gives it a free one, that only the server reaches unless you open it to everybody |
| **Runtime** | It is there when the server has gVisor or Kata Containers, which keep the code further from its kernel. The panel does not install them |

**Run a command** runs it in `/workspace` and shows what it wrote. For more than that, open the terminal of its container in **Containers**.

## From a program

[An access token](access.md#access-tokens) can be only for sandboxes: it opens them, runs commands in them and moves files, and sees nothing else of the panel. This opens one, writes a file and runs it:

```bash
API=https://panel.example.com:9700/api/v1/servers/1/sandboxes
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" -d '{"name":"try","template":"python","minutes":15}' $API
curl -X PUT -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"files":[{"path":"hello.py","content":"print(6 * 7)"}]}' $API/try/files
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" -d '{"command":"python hello.py"}' $API/try/run
curl -X DELETE -H "Authorization: Bearer $TOKEN" $API/try
```

The agents do the same with [their own tools](agents.md).

## How far you can trust one

It is a container, not another machine: it shares the kernel of the server. It is good for code that you do not know, and for the mistakes of an agent. For code that somebody hostile wrote, install gVisor in the server and choose it, or use a server that has nothing else.

- A server has 20 sandboxes at once.
- Nothing limits how much disk one uses.
- The audit log says who opened each one and who ran something in it, and never what.
