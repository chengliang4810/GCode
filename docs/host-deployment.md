# Linux 宿主部署

`cmd/gcode-server` 可在无桌面环境运行，服务账户负责项目、会话、模型请求、自动化、文件操作和终端进程。服务运行期间可连接桌面和 Android 客户端。

## 1. 构建

在仓库根目录根据目标架构构建。以下命令面向 Linux amd64，ARM64 主机改用 `GOARCH=arm64`。

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o gcode-server ./cmd/gcode-server
```

宿主应具备 Git、Bash 和业务项目需要的工具。程序内嵌与宿主平台匹配的 ripgrep。确认安装的二进制可执行，使用 `gcode-server --version` 查看提交、存储格式和远程协议版本。

## 2. 服务目录

[systemd 单元](../deploy/systemd/gcode-server.service) 使用 `gcode` 账户和组。适配已有环境时一起检查工作目录、HOME、PATH、时区和写入路径。

| 路径 | 用途 |
| --- | --- |
| `/opt/gcode/bin/gcode-server` | 程序文件。 |
| `/opt/gcode/config` | 服务 HOME 和固定配置目录。新安装时使用空目录。存放身份、凭据、设置和存储位置登记。 |
| `/opt/gcode/data` | 可选的独立运行数据目录，在设置中指定后重启生效。首次注册时使用空目录。 |

配置目录和数据目录由服务账户独占。单元的 `ReadWritePaths` 默认只包含以上两个目录。如果要编辑其他目录的项目，还需检查该项目的文件权限及单元的 `ProtectHome`、`ReadWritePaths`。服务进程和手动启动的命令使用同一账户和 `--data-dir`。

## 3. 连接与配对

未配置远程访问时，服务只监听 `127.0.0.1:27655`。要让其他设备连接，先在服务停止时使用交互终端运行下列命令。

```sh
/opt/gcode/bin/gcode-server configure --data-dir /opt/gcode/config
```

选择客户端可达的 HTTPS 直连地址，或填写 WSS 中继地址和可选密码。配置保存在 `remote-access.json`。命令行可用 `--listen`、`--advertise`、`--relay`、`--relay-password-file` 覆盖相应配置。中继模式下 `--listen` 仅允许回环 IP，用于握手探活，不能同时设置对外监听或直连邀请。指定直连地址或中继且未提供证书时，宿主自动生成自签证书。使用现有证书时同时提供 `--tls-cert` 与 `--tls-key`。连接地址、证书指纹和中继配置见[中继与直连](relay.md)。

安装单元后由管理员启动 `gcode-server.service`。也可以在前台运行同一程序。以下两条命令分别在服务终端和另一交互终端执行。已有服务时只运行第二条。

```sh
/opt/gcode/bin/gcode-server --data-dir /opt/gcode/config
/opt/gcode/bin/gcode-server pair --data-dir /opt/gcode/config
```

`pair` 从运行中的宿主请求限时邀请。客户端扫描二维码或粘贴邀请链接。再次申请会替换上次的本机邀请。首次设备为管理员，后续设备默认具备控制权限。要向指定设备开放交互终端，启动时用 `--terminal-devices` 传入逗号分隔的设备 ID。设备权限和重连行为见[远程协议](remote-protocol.md)。

`--pair` 是独立的首次引导操作，要求配置目录未被占用，生成首台设备的配对码后退出。非交互环境下从配置目录的 `pairing-code` 获取一次性配对码。邀请、令牌和调试日志需单独保护。

## 4. 检查与恢复

```sh
/opt/gcode/bin/gcode-server --data-dir /opt/gcode/config --verify
/opt/gcode/bin/gcode-server --data-dir /opt/gcode/config --probe
```

- `--verify` 只读检查配置目录、锁、位置登记、当前数据根标记和凭据文件类型，在 Linux 上还检查凭据权限。结果为 JSON。正常返回 0，异常返回 1，结构正常且已被运行中宿主占用时返回 75。
- `--probe` 访问运行中服务的握手接口，核对宿主 ID 和协议版本。手动指定监听地址或 TLS 参数时使用与服务相同的选项。此命令允许自签证书，核验设备身份仍需配对时的指纹。
- 服务由 systemd 管理时通过 `systemctl status gcode-server` 和 `journalctl -u gcode-server` 查看启动与连接问题。客户端断开后任务继续，停服前先处理运行中的任务。
- 备份前停止服务，保存整个固定配置目录、`location.json` 中登记的全部数据目录，以及项目和工作树。保留原路径、身份密钥、证书和所有者权限。同版本恢复后先执行 `--verify`，再启动、配对或重连，检查历史会话和任务。
