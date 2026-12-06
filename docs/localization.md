# SnipGo 本地化验证

在「偏好设置 → 外观与主题 → 语言」选择跟随系统、简体中文或 English。MyGo 保存语言选择并重绘原生界面。SnipGo 同步更新已经打开的窗口标题和菜单栏菜单。macOS 自己提供的面板和权限提示从下次启动开始读取应用语言。

## 文案与协议

- 在 `locales/zh-Hans.json` 新增源文案和参数定义，在 `locales/en.json` 补齐翻译，再运行 `go tool mygo generate`。把生成的 `locales/catalog_gen.go` 和两个目录文件一起提交。
- 数量和动态内容使用带类型的整句消息。通过固定 Key、动作或数据 ID 保留控件身份。对话框、托盘与右键菜单在创建时读当前语言，已经打开的窗口通过 `OnLocaleChanged` 更新标题。
- `snipgo help` 的说明文字按 `MYGO_LOCALE`、`LC_ALL`、`LC_MESSAGES`、`LANG` 依次选择语言。未匹配时用简体中文。命令、参数、退出码、`--json` 和 IPC 字段沿用原契约。系统 API 返回的诊断详情可随 macOS 的语言显示。
- `resources/darwin/<语言>.lproj/InfoPlist.strings` 保存麦克风和系统音频说明。MyGo 从目录配置写入 `CFBundleDevelopmentRegion` 和 `CFBundleLocalizations`。

## 回归检查

1. 运行 `scripts/check-localizations.sh`。MyGo v0.11.1 会把缺译或译文漏掉占位符报成警告，脚本会让 CI 失败。
2. 运行 `CGO_ENABLED=0 go test -count=1 ./...`、`go test -race -count=1 ./...` 和 `go tool mygo vet .`。`TestLocalizedCompactLayouts` 覆盖英文和 `en-XA` 在紧凑窗口及 150% 字号下的控件。语言选择器测试验证键盘操作和重新打标签后仍保有焦点。Swift 测试使用合成帧和音频。
3. 运行 `go tool mygo build -platform darwin/arm64,darwin/amd64,darwin/universal -skip-dmg`，再运行 `scripts/check-localizations.sh build/darwin-*/*.app`。检查各包的双语权限说明、默认语言及资源位置。
4. 真机验证使用独立显示名称、Bundle ID、数据目录和合成素材的测试包。打开设置和已有内容窗口，通过键盘切换英中，确认窗口、编辑内容和菜单动作都保留，再分别验证显式语言和跟随系统能跨重启。用 `MYGO_LOCALE=en-XA` 跑一次伪语言，该模式适合检查布局和漏掉的目录文案。验证实际语言保存时应移除 `MYGO_LOCALE`。
