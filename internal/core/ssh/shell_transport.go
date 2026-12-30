// 文件用途：远程 shell 传输契约。本地 shell 启动本机 shell 进程；SSH 传输在共享
// master 连接上打开 ssh 通道，并在 shell 重建时恢复上次上报的远端目录。
// 来源：core/ssh/shellTransport.ts
package ssh

import "github.com/linanwanttodo/TNT/internal/core/tools"

// ShellTransport 与 tools 包的远程 shell 契约相同，这里直接复用该接口，
// 避免在 ssh 与 tools 两处维护同一形状（TS 侧 shellTransport.ts 与
// tools/shellSession.ts 是分别声明的同名接口）。
type ShellTransport = tools.ShellTransport

// ShellSpawnSpec 是传输层给出的进程启动参数。
type ShellSpawnSpec = tools.ShellSpawnSpec
