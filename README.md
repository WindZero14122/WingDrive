# WingDrive 0.6.10 (Windows x64 开发预览)

天翼云盘第三方客户端。安装版运行 `dist/WingDrive-0.6.10-windows-x64-setup.exe`，仅安装给当前用户；便携版解压 `dist/WingDrive-windows-x64.zip` 后运行 `WingDrive.exe`，保留同目录的 `wing-core.exe`、DLL 和 data。更新前请退出客户端，安装版与便携版使用独立程序目录，共用当前 Windows 用户的本地数据。更新清单签名不等于 Windows Authenticode 代码签名，程序仍未做代码签名。

**升级注意**：从 0.6.0 起，首次读取每个账号的旧队列时，先在同一目录建临时 SQLite 库，回读比对成功后原子替换，保留原文件名和账号锁。0.6.0 以前的版本不能读取迁移后的队列。需要回退时，请在升级前退出所有客户端并备份 `%LOCALAPPDATA%\WingDrive`，不要交替使用新旧版。

首次扫码后，Windows 当前用户的 DPAPI 加密会话保存在 `%LOCALAPPDATA%\WingDrive\session.v1.dpapi`，不保存密码。关窗后重启自动恢复；卸载保留本地数据。若要清除账号，请在卸载前分别退出登录。网络失败可刷新，服务端登录失效时请退出并重新扫码。

`desktop/` 是独立 Flutter 入口，复用红枫 Windows runner。`core/` 是随包启动的 Go 核心，通过标准输入输出收发 JSON，仅在用户挂载虚拟磁盘时临时开启回环 WebDAV 服务。

## 当前功能

- Windows 0.6.10 distinguishes a different sign-in account from unavailable same-account proof. If a full authenticated login name is unavailable, use the official cloud189 website for recycle or sharing; the existing authorization check remains mandatory.

- Windows 修复：固定品牌区和账号区不再被滚动侧栏的选中底色遮挡。本次只提供 Windows x64 安装版和便携版，不包含 Android 安装包。

- Windows 应用、系统托盘和安装程序使用橙色折纸文件夹图标，包含 16–256 像素的透明图标资源。

- 家庭云批量上传复用首次目录和目标检查的同一份新鲜结果，提交前仍重新核对原目录 ID 和目标冲突。云端暂未列出已提交文件时，后台会在有限次数内只读复核，不占上传名额、不重传或重复提交；没有确认的项目继续显示为待确认，可手动核对。
- Windows 批量上传：用「上传 → 上传文件夹」选目录，普通队列容量不足时自动创建一张批量任务卡。每组最多录入 50 万项（文件和空目录），只把一小批文件放进活动队列。旧版已达到 10 万项的任务，升级后从原卡片点「继续」，不要新建同一个任务；已记录的进度、失败和冲突仍然保留。移除批量任务只会丢弃本机记录和断点，不会删除源文件或已上传的云端文件。Android、备份和同步不使用此流程。
- Windows 传输中心显示当前上传与下载的有效负载速度（MB/s，1 MB = 1,000,000 字节），批量卡片同时保留项/秒。秒传、已保存断点和目录扫描不算传输流量。
- 家庭云查找已有目录或文件时，找到精确匹配后不再读取剩余分页；已有上传目录的检查不再占用建目录锁。未找到的名称仍会检查全部分页，保留覆盖与回执核对。批量上传会在提交前重新确认原目标目录的 ID，目录已被移动或替换时拒绝提交。
- Windows 的「上传 → 上传文件夹（只传源码）」在提交前显示本次扫描的排除结果；普通上传仍按原方式运行。此模式跳过 `.git` 和常见依赖、缓存及构建目录（`node_modules`、`.dart_tool`、`.gradle`、`.cache`、`__pycache__`、`build`、`dist`），不读取被排除目录的子项。它不是按源码后缀筛选，也不会识别密钥；隐藏配置和其他文件仍可能上传。若扫描后本地目录有变化，实际项目数可能不同，排除规则不变。
- 已创建「只传源码」批次时，不要用旧版继续同一账号的批量清单。旧版会拒绝读取该清单以避免按完整上传恢复；请重新打开新版，不要删除清单。
- 批量上传扫描时会跳过或拒绝检测到的符号链接、目录联接和其他不支持的重解析项。需要保留完整依赖环境时，应先用支持链接语义的工具归档并核对归档内容。

- 传输过程中只轮询有变化的任务，首次读取、列表结构变化或增量失配时重新获取完整记录。无活动任务时停止进度轮询。
- “Windows 设置”可关闭后台传输通知和视图记忆。窗口最小化或隐藏到托盘时，一批任务结束后汇总完成或异常提醒，不显示文件名。点击通知打开传输中心，提醒显示受 Windows 通知设置影响。
- 默认记住列表或网格、排序字段与方向、大小列宽。关闭后下次启动恢复默认视图。偏好保存在 `%LOCALAPPDATA%\WingDrive\window.json`，同一 Windows 用户的账号共用，不含登录信息和文件路径。
- 列表和网格支持鼠标左键拖动框选、Ctrl 追加选择、边缘自动滚动。单击空白处取消选择。
- 输入关键词即时筛选当前目录，回车搜索此处及子目录。搜索框右侧菜单可改为从当前云盘根目录或当前账号的所有云盘开始搜索。逐目录读取，每轮最多请求 40 个目录，可停止或继续。结果显示所属空间与路径，点击文件可定位到所在目录。
- 在“切换账号”里点击当前账号，查看脱敏账号、各空间已用及剩余容量。优先显示本机备注，若服务端提供合适的昵称也会显示，头像使用本地首字。不会因读取资料而遍历网盘目录。
- 0.5.4 起，在“Windows 设置 → 检查更新”选择包含 `wingdrive-update.json` 和对应包的目录。只接受同一发布密钥签名的更高版本，选择安装版或便携版，再选择另一个文件夹保存。核对大小和 SHA-256 后才写入最终文件，不覆盖同名文件、不自动运行。当前没有公开在线源，旧版本首次升级需手动完成。
- 在个人云或家庭云打开目标目录，通过侧栏“虚拟磁盘”选择空闲盘符，将当前目录临时映射为只读 Windows 网络驱动器。一次一个目录，不自动重连。退出前请关闭占用文件，切换账号前先断开。仅用于可信本机，其他本机程序也能读取挂载内容。
- 依赖 Windows WebClient，受系统 WebDAV 缓存、文件大小和超时限制；大文件建议用传输中心。仅监听 `127.0.0.1`，每次随机端口和路径，不改服务配置。异常结束后若残留不可用盘符，请在资源管理器中断开对应网络驱动器。
- “备份与同步”支持每个账号最多 8 条本地文件夹规则。选定目标后，以本地文件夹名创建或合并云端子目录。当前账号登录后补扫，运行期间监听文件变化，每 5 分钟补扫一次。关闭客户端后停止，暂停或移除规则不会取消已经入队的任务。
- 默认单向备份，旧规则不变。选“双向同步”会将双方独有的文件和空目录复制到对方；一侧删除或改名后，原路径可能被另一侧补回。只关联可信的普通资料目录，不要关联程序、系统或启动目录。双向规则不能与其他规则的本地或同一盘内云端目录重叠。
- 双向同步按内容摘要比较同名文件，扫描需要读取本地同名文件。内容不同或不能确认一致时等待处理，默认从本地传到云端；仅云端偏离已知共同版本时默认下载。可以在传输中心切换方向，再次确认后才会覆盖。跳过或保留两份后，原路径仍有差异时会再次提示。同步不会自动删除文件。
- 备份只上传，不传播删除。同名文件等待手动处理；跳过后仍可能在下一轮扫描出现。以相对路径、大小和修改时间判断变化，不检测仅内容变化但大小和时间不变的文件，也不主动修复已从云端删除的副本。清理已完成任务不会清除备份记录。移除规则或退出该账号才会清除相应规则及记录。
- 单次备份扫描最多 5000 个文件及空目录，受传输队列剩余容量限制。拒绝客户端数据目录、链接和已被替换的备份根目录，不支持 UNC 路径。
- 侧栏“Windows 设置”可单独启用右键上传和登录 Windows 时启动，默认关闭，仅对当前 Windows 用户生效。移动或删除便携版前请先关闭这两项，其他路径的副本不会接管原设置。
- 在资源管理器中右键单个本地文件或文件夹，选择“上传到 WingDrive”（Windows 11 可能在“显示更多选项”中）。已有同路径客户端时转交现有窗口；登录后核对本地路径、账号，选择个人云或家庭云的目标目录，确认才加入传输队列。
- 侧栏“切换账号”可添加、切换最多 8 个账号，显示脱敏登录名，可设置本机备注。再次扫码同一账号会更新登录，不重复创建。每个账号独立保存收藏、传输设置和任务。切换前请先暂停活动传输；切回后手动继续。网页授权不随账号保存。
- 退出仅移除当前账号，若有其他账号会提示接下来切换的账号。旧版单账号记录可直接读取；添加第二个账号后请勿再使用旧版客户端写入登录记录，以免丢失其他账号。
- 个人云分享和回收站为实验功能。侧栏“网页授权”需要使用当前账号再次扫码，网页会话只保留到本次进程结束。桌面扫码登录仍可独立恢复。已验证网页二维码生成与取消，扫码后的操作仅完成模拟测试，尚未通过真实账号验收。
- 个人云“更多操作”支持单项私密分享（1 天、7 天、永久，访问码由服务端生成）。转存分享时先列出内容，再确认保存到当前个人云目录。文件夹链接转存其中的顶层项目，最多 500 项，遇到同名项目停止。
- 个人云回收站按页读取。还原或彻底删除前重新核对单条记录，不提供一键清空。类型不明的记录仅展示。
- PDF 预览使用同目录 `wing-pdf.exe` 调用 Windows PDF 组件，支持 32 MiB 以内未加密文档的翻页、缩放、旋转。预览不写入下载目录。
- UTF-8 文本最多读取前 256 KiB，可复制原文。Markdown 可切换排版与源码，不主动加载链接图片。常见代码在 65536 个 UTF-16 代码单元以内提供语法高亮。
- 在传输中心可定位已完成的下载，常用文档和媒体文件还可用默认应用打开。请只打开可信来源的文件。

- 个人云与家庭云浏览、列表和网格、多选、右键菜单、文件属性、目录筛选与递归搜索、收藏和最近访问。支持重命名、复制、移动、删除和跨空间复制。
- 图片、文本、视频和音频预览。可选择或拖入文件和文件夹上传；选中文件夹或多个项目后，下载到指定目录。递归保留子目录和空目录，合并已有目录，不自动覆盖同名文件。
- 整批扫描通过后才会入队，每个文件和空目录各占一条记录。目录深度上限为 128 层；含链接、Windows 不兼容名称或大小写冲突的目录请先整理再传输。
- 上传或下载遇到已有同名文件时，打开传输中心的“待处理”，选择保留两份（自动编号）、跳过或确认覆盖。覆盖只授权当前尝试，提交前复查目标；重启后需继续任务并重新确认。清除已完成记录也会清除已跳过记录。
- 传输中心支持暂停、继续、重试、重新开始、移除和清除完成记录。默认 3 个任务并发，可设置 1 至 8 个；降低并发时已有任务继续，新任务等待空位。上传和下载分别共享限速。
- 当前 Windows 源码中，关闭主窗口会收进托盘并继续传输；左键恢复窗口，右键可打开传输中心或退出。退出前会确认是否暂停活动传输。重启后未完成的活动任务转为暂停，不自动消耗流量。
- 「传输中心 → 失败 → 全部重试」把失败的普通上传重新排队并保留断点，不影响已完成、暂停、下载或等待解决冲突的任务。对已经提交但暂未确认的上传，重试只核对云端结果，不重新上传。超大目录的失败项仍在对应批量卡片中处理。
- `tasks-*.dpapi` 使用系统 `winsqlite3.dll`，每个账号最多 5000 条任务。任务、备份规则和索引使用 AES-256-GCM 分行加密，随机密钥由当前 Windows 用户的 DPAPI 保护。数据库结构和记录数量不加密。每行密文最多 16 MiB，任务和规则密文合计最多 127 MiB。退出登录会清除该账号的收藏和传输记录，请先完成或移除未完成任务。
- 下载临时文件位于目标目录，名为 `.wing-*.part`。续传前检查文件标识和大小，完成时核对可用的云端 MD5。上传只保存云端已确认的分片，暂停后显示的进度可能回退至最近的分片边界。云端断点过期时可选择重新开始。

## 后续开发清单

1. 文件管理：检查真实账号的昵称和各盘容量展示。
2. 传输：实机核验系统通知展示及点击恢复。
3. 实际核验个人云分享与回收站，确认家庭云接口支持范围。
4. Windows 集成：正式发布源、安装与卸载实机验收。
5. Android：复核原生核心安全告警，验证 APK、扫码和重启恢复，再接入文件传输、后台服务、相册备份和系统分享。

## Android 开发分支

目前仅有源码，未通过安装和真机验收。`desktop/lib/mobile.dart` 是独立的 Flutter 手机入口，复用桌面端的 JSON 通信和 Go 云盘驱动。已实现扫码、恢复登录、退出确认、个人云与家庭云切换、目录浏览、下拉刷新、图片缩放和文本预览。扫码需要另一台设备上的天翼云盘 App。手机端尚未开放传输操作。

Android 8.0 及以上、ARM64。系统 Keystore 保护应用数据密钥，密钥经匿名管道送入核心；应用私有的 `noBackupFilesDir` 内保存加密会话和按账号隔离的加密队列快照。沿用 `.dpapi` 文件名，但 Android 使用 AES-256-GCM，不与 Windows 交换账号文件。清除应用数据或卸载会丢失本机登录记录。

**安全复核待办（2026-12-16）**：本机构建的 `libwingcore.so` 被火绒按 `Trojan/Linux.Agent.bok` 隔离，原因尚未确认。复核前不要安装、运行或分发，不要关闭防护或加入白名单。复核应包括工具链来源、源码及独立可信环境的构建结果，必要时联系安全厂商判定。

构建入口为 `build-android.ps1`，使用项目 `.work` 下的 Go、Flutter 和 Pub 缓存、本机 JDK 17、Gradle 9、Android SDK 36、Build Tools 36.0.0 和 NDK 27.0.12077973。构建脚本检查 ELF 架构、16 KiB 对齐、APK 签名和包内核心哈希。预览包只使用调试签名，不是正式发布包。可在 `desktop` 目录单独执行 `flutter test --no-pub test/mobile_test.dart` 验证模拟界面，不启动原生核心。

## Windows 构建

构建带更新功能的双包时，在带 `-InnoCompiler` 的命令后追加 `-SignUpdate`。仅首次创建新的发布渠道时再加 `-InitUpdateKey`。妥善保管 `.work/signing/wingdrive-update.dpapi`，不要清理、提交或分发；它由当前 Windows 用户 DPAPI 保护，复制到另一台电脑不能直接解密。丢失密钥后旧客户端无法信任新密钥，需要手动升级。无 `-SignUpdate` 的开发构建禁用检查更新，勿分发旧清单。

可选 `-UpdateURL` 指定以 `/` 结尾、不重定向的 HTTPS 目录，放入同次构建的安装包、便携包和签名清单。仅手动点击在线检查时访问。清单使用 RSA-3072 / SHA-256 签名，公钥编入核心，单包上限 256 MiB。

可用 PowerShell 7 和 Inno Setup 6 编译安装版。在下方构建命令追加 `-InnoCompiler 'D:\Inno Setup\ISCC.exe'`，或保留 Release 目录和对应 ZIP，运行 `./installer/build.ps1 -Compiler 'D:\Inno Setup\ISCC.exe'`。打包前逐文件核对 SHA-256，完成后核对安装程序版本。脚本不会运行安装程序。

使用 Go 1.26、Flutter 3.47.5、Visual Studio 2022 C++ 桌面工具和 Windows SDK。需要允许 Flutter 创建插件符号链接。运行 `./build-windows.ps1`，未注册的 Build Tools 可用 `./build-windows.ps1 -VcVars 'D:\AgentTools\VSBuildTools\VC\Auxiliary\Build\vcvars64.bat'`。优先使用 `.work/go` 和 `.work/flutter`，否则从 PATH 查找。测试：

```powershell
go -C core test ./...
go -C core/cloud189 test ./...
cd desktop
flutter analyze
flutter test
```

## 许可证与上游

WingDrive 整体按 [GNU GPL v3](LICENSE) 发布。仓库中经修改引入的 `core/cloud189/` 继续保留 [Apache-2.0](core/cloud189/LICENSE) 与[变更声明](core/cloud189/UPSTREAM.md)。分发二进制时应同时提供对应版本的源码和构建脚本，并保留适用许可证与声明。WingDrive 是非官方天翼云盘客户端，与服务提供方无隶属关系。

- [honmaple/maple-file](https://github.com/honmaple/maple-file/tree/168a40c12f3aa3febac25777d25c00ce43b3aee2)，保留原 GPL 许可证。`app/`、`server/` 和原发布工作流作为参考归档于 `docs/upstream/maple-file-release.yml`，不会在本仓库运行。
- [gowsp/cloud189](https://github.com/gowsp/cloud189/tree/cb51d6aef0bf9dc1e521c7968843350a27af2c77)，`core/cloud189/` 只保留客户端依赖包与测试，见其 Apache-2.0 LICENSE。WingDrive 修改了登录回调、请求取消、异常处理、文件操作和断点传输。常规单元测试不需要真实账号。

---

## 以下为红枫云盘原项目说明，不代表 WingDrive 已实现的功能

<div align="center">
  <img src="./app/assets/icon/icon-windows.png" width="150" />
  <h1>红枫云盘</h1>
</div>

<div align="center">
  <a href="https://github.com/honmaple/maple-file/releases/tag/v1.2.0" target="_blank">
    <img src="https://img.shields.io/badge/Release-1.2.0-brightgreen.svg">
  </a>
  <a href="https://apps.apple.com/cn/app/红枫云盘/id6743229674" target="_blank">
    <img src="https://img.shields.io/badge/App%20Store-black.svg?logo=apple">
  </a>
  <a href="https://github.com/honmaple/maple-file/blob/master/LICENSE" target="_blank">
    <img src="https://img.shields.io/badge/License-GPL3.0-blue.svg">
  </a>

 [主页][home] | [下载][download] | [帮助文档][document]
</div>

[home]: https://fileapp.honmaple.com
[document]: https://fileapp.honmaple.com/guide/introduction.html
[download]: https://github.com/honmaple/maple-file/releases/tag/v1.2.0

> 使用 **Flutter** 实现的无服务端多协议云盘文件上传和管理APP

## 技术说明

- 客户端基于 `Flutter`，文件管理能力由内嵌的 Go 服务提供。
- Go 侧存储驱动当前统一基于 [`github.com/honmaple/cloudfs`](https://github.com/honmaple/cloudfs) 构建。
- 仓库内已不再维护大批本地协议驱动实现，优先直接复用 `cloudfs` 原生驱动与中间件能力。

## 支持的存储
   - [X] 本地文件
   - [X] FTP
   - [X] SFTP
   - [X] S3
   - [X] SMB
   - [X] Webdav
   - [X] Foxel
   - [X] Alist/OpenList
   - [X] Google Drive
   - [X] OneDrive
   - [X] 又拍云
   - [X] 115网盘
   - [X] 夸克网盘
   - [X] Github
   - [X] Github Release
   - [X] Mirror(镜像站，支持文件查看和下载，支持格式：清华源、阿里源或者其他 **NGINX** 文件列表源)

| 存储            | 文件列表 | 新建目录 | 重命名 | 移动 | 复制 | 删除 | 上传 | 下载 |
|----------------|--------|--------|-------|-----|-----|-----|-----|-----|
| 本地文件         | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| FTP            | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| SFTP           | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| S3             | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| SMB            | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| Webdav         | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| Foxel    | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| Alist/OpenList | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| Google Drive   | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| OneDrive       | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| 又拍云          | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ✅  | ✅  |
| 115网盘         | ✅     | ✅     | ✅    | ✅  | ✅  | ✅  | ❌  | ✅  |
| 夸克网盘         | ✅     | ✅     | ✅    | ✅  | ❌  | ✅  | ❌  | ✅  |
| Github         | ✅     | ❌     | ❌    | ❌  | ❌  | ❌  | ❌  | ✅  |
| Github Release | ✅     | ❌     | ❌    | ❌  | ❌  | ❌  | ❌  | ✅  |
| Mirror         | ✅     | ❌     | ❌    | ❌  | ❌  | ❌  | ❌  | ✅  |

## 功能
   - 支持文件列表查看/复制/移动/删除/重命名/上传/下载
   - 支持桌面端拖拽上传(文件或者文件夹)
   - 支持文件多选及操作
   - 支持文件列表信息缓存
   - 支持回收站
   - 支持视频、音频、图片和文本文件的预览
   - 支持文件加密和压缩
   - 支持各存储之间的备份和同步(**测试中**)
   - 支持多语言(中文、英文)
   - 支持 **Web**, **Android**, **MacOS** 和 **Windows**

## 截图
<table rules="none">
  <tr>
    <td width="33%"><img src="./example/screenshot/01.png" /></td>
    <td width="33%"><img src="./example/screenshot/02.png" /></td>
    <td width="33%"><img src="./example/screenshot/03.png" /></td>
  </tr>
   <tr>
    <td width="33%"><img src="./example/screenshot/04.png" /></td>
    <td width="33%"><img src="./example/screenshot/05.png" /></td>
    <td width="33%"><img src="./example/screenshot/06.png" /></td>
  </tr>
</table>

<table rules="none">
   <tr>
    <td width="50%"><img src="./example/screenshot/desktop-01.png" /></td>
    <td width="50%"><img src="./example/screenshot/desktop-02.png" /></td>
  </tr>
</table>
