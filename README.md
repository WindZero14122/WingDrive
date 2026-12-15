# WingDrive 0.1.1 (Windows x64 开发预览)

天翼云盘第三方客户端。解压 `dist/WingDrive-windows-x64.zip` 后运行 `WingDrive.exe`，保留同目录的 `wing-core.exe`、DLL 和 data。首次扫码后，Windows 当前用户的 DPAPI 加密会话保存在 `%LOCALAPPDATA%\WingDrive\session.v1.dpapi`，不保存密码。关窗后重启自动恢复；点击“退出登录”清除本机保存的会话。网络失败可刷新，服务端登录失效时请退出并重新扫码。

`desktop/` 是独立 Flutter 入口，复用红枫 Windows runner。`core/` 是随包启动的 Go 核心，通过标准输入输出串行收发 JSON，不开放本地 HTTP 端口。个人云、家庭云、当前目录过滤、新建文件夹、单文件上传和下载已接线。点击文件打开另存为，遇到已有文件请改名。暂不支持传输队列、断点恢复或后台托盘。

## Windows 构建

使用 Go 1.26、Flutter 3.47.5、Visual Studio 2022 C++ 桌面工具和 Windows SDK。需要允许 Flutter 创建插件符号链接。运行 `./build-windows.ps1`，未注册的 Build Tools 可用 `./build-windows.ps1 -VcVars 'D:\AgentTools\VSBuildTools\VC\Auxiliary\Build\vcvars64.bat'`。优先使用 `.work/go` 和 `.work/flutter`，否则从 PATH 查找。测试：

```powershell
go -C core test ./...
go -C core/cloud189 test ./...
cd desktop
flutter analyze
flutter test
```

## 上游

- [honmaple/maple-file](https://github.com/honmaple/maple-file/tree/168a40c12f3aa3febac25777d25c00ce43b3aee2)，保留原 GPL 许可证。`app/`、`server/` 和原发布工作流仍对应红枫，不是 WingDrive 构建入口。
- [gowsp/cloud189](https://github.com/gowsp/cloud189/tree/cb51d6aef0bf9dc1e521c7968843350a27af2c77)，`core/cloud189/` 只保留客户端依赖包与测试，见其 Apache-2.0 LICENSE。WingDrive 修改了登录回调、请求取消和异常处理。未运行需要账号的集成测试。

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
