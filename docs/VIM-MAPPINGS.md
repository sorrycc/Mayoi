# Mayoi Vim 键位迁移

本功能在 Mayoi 原生 Vim 模式上增加**用户级、非递归**映射。默认不加载示例，未配置时原生键不变。不从项目的 `.mayoi/settings.json` 加载映射，避免打开别人的项目就执行项目内定义的命令。

## 开发版与官方版并存

需要 Go 1.27.3；Linux 另需 GTK 3。不要运行安装脚本或替换官方版。使用独立的工作目录和数据目录：

```sh
git clone --branch feat/vim-key-mappings https://github.com/ranbatian/Mayoi.git mayoi-vim-dev
cd mayoi-vim-dev
export MAYOI_DATA_DIR="$HOME/.mayoi-vim-dev-data"
mkdir -p "$MAYOI_DATA_DIR"
# 全新开发版目录时复制。已有开发版配置时，手动合并，不覆盖。
test -e "$MAYOI_DATA_DIR/settings.json" ||
  cp docs/vim-mappings.example.json "$MAYOI_DATA_DIR/settings.json"
bash scripts/dev.sh
```

`scripts/dev.sh` 启动 **Mayoi Dev**，使用单独的应用标识；上面的 `MAYOI_DATA_DIR` 让设置、窗口状态和历史与官方版隔离。建议测试期间不要在开发版登录设置同步；两版仍可能共用 `~/.mayoi` 下的用户插件和脚本。无需安装开发版 CLI 或修改文件关联。

也可从开发版菜单打开 **文件 → 打开设置 (JSON)**，把[完整示例](vim-mappings.example.json)中的 `vim` 和 `vimMappings` 合并到当前用户设置。删除整个 `vimMappings` 或设为 `null` 会保留原生 Vim、关闭映射；`"vim": false` 会关闭 Vim 模式。有效配置随设置保存更新，无需重启。

## 规则、优先级与常用键

| 模式 | 示例键位 | 行为 |
| --- | --- | --- |
| 普通、可视字符、可视行 | `H` / `L` | `^` / `g_`：到本行第一个／最后一个非空字符；可视模式保留起点 |
| 普通、可视字符、可视行 | `J` / `K` | `5j` / `5k`：按原生纵向移动五行；`2J` 移动十行，在文件边界停住 |
| 操作符等待动作 | `H` / `L` | 如 `dH` / `dL`，沿用原生动作的包含边界、计数及撤销规则 |
| 插入 | `jj` | 连续按下时退出插入；单个 `j` 直接走原生输入，不等待超时 |
| 普通 | 空格 `/` | 项目搜索 `edit.findInFiles`，不是 Vim 的 `/` 正则搜索 |
| 普通 | 空格 `p` / `s` | 快速打开文件 `go.quickOpen` / 当前文件符号 `go.symbol` |
| 普通 | 空格 `gg` / `gdf` / `ga` | 源码管理 `view.scm` / 当前文件变更 `git.openChanges` / 全部变更 `git.openAllChanges` |

- `normal`、`visual`、`operatorPending` 和 `insert` 分开配置。输入用 `before`，结果用 `after` 或 `commands`，不要同时设置。普通和可视模式的 `commands` 只接受 **一个** Mayoi 命令 ID，不接受 VS Code 命令参数对象、脚本或多个命令。键名是可打印 ASCII 字符，`<Leader>`、`<Space>` 和字面空格均指空格；`<Esc>` 是保留键。
- 全局快捷键、编辑器弹窗以及已有原生子命令的参数优先。比如正在 `f` 等待一个字符时，`fH` 仍是查找大写 H；操作符只有在等待**动作起点**时才应用映射。未被映射的键使用原生行为。映射结果直接交给原生 Vim 解析，不再进入映射，所以不会递归。宏和 `:normal` 本身使用原生键；映射到 Mayoi 命令的动作不会写入 Vim 宏。
- 多键前缀每键默认等 **300 ms**，`timeoutMs` 允许 **50–5000**。Esc 或失焦可取消。前缀期间按错键会吃掉该无效序列，避免误执行编辑命令；超时则丢弃旧前缀，下一个键从头处理。只有起始键被某条规则占用时才拦截，示例里空格不再是原生的右移键。配置不允许同模式重复或一条序列是另一条的完整前缀。
- 插入只支持 **一条**重复小写字母映射到 Esc。Mayoi 首先保留原生输入，再在确认两个连续的单字符提交后撤掉这两次输入；超时、其他字符、Esc、光标移动、粘贴和原生预编辑保留文本。不会根据一段多字符文本猜测按键。处于可见输入法预编辑或活动代码片段时不触发；这些路径仍由原生控件处理。没有预编辑、且逐个提交纯 ASCII 的输入源，Mayoi 会按普通打字处理。极端情况下，多个输入被合并到同一帧、无法分辨先后时，优先留下文本而不退出。
- 增量保存不合法的 `vimMappings` 会提示出错的模式和条目，并保留本窗口上次有效配置；首次启动就不合法时保持原生。修正后重新保存。整份 JSON 无法解析时，沿用 Mayoi 原有的设置加载规则。

## 第二阶段：VSCodeVim 差异

以下不自动导入，也不声明两个编辑器结果等价。文档中的原始附录仍是原始证据。

| 项目 | 判断 |
| --- | --- |
| 普通 `f/F` | Mayoi 原生是行内字符查找。用单键配置覆盖会吃掉查找起点，改变 `f<char>` / `F<char>` 的习惯。普通 `s/S` 是原生替换动作，不等同于 EasyMotion；示例保留这四个键。 |
| 普通 `s → cl` | 配置能够表达这一原生命令，但不给默认示例；原来的 `f/F → s/S` 有插件、原生动作和 `handleKeys` 语义交叠，不能从摘录判定意图。 |
| `S → ^C` | 属于多个原生命令，超出本阶段的单 action 子集；保留原生 `S`。 |
| 可视 `f → s` | 原生 `f` 是查找；可视 `s` 在 Mayoi 本身会改动选中文本，不是找字符。不要直接迁移。 |
| 操作符 `f/F → z/Z` | Mayoi 的 `z/Z` 不是能独立完成的 operator motion；不能当移植后的等价动作。 |
| 可视、操作符 `ai → aI` | Mayoi 支持词、段落、括号等文本对象，但没有 `aI` 缩进对象。VSCodeVim 另有普通模式插件等场景，未实现此映射。 |
| 原文空字符串、重复 `J/K` | 当前 VSCodeVim 源码将空字符串归一化为 `<>`，不是 Leader。同模式先处理递归表，再处理非递归表；同一表从后向前，先入映射表的同键项保留并报告重复。原摘录重复 `J/K` 的目标恰好相同；这里只写一次。具体旧版 VS Code 插件未在用户电脑上运行。 |
| `vim.handleKeys` | VSCodeVim 只对扩展声明绑定的键查 `handleKeys`。当前清单未单独声明字母 `v/f/F/s` 的快捷键，因此写 false 不能阻止它们经文本输入路径进入 Vim；`<C-f>` 等声明过的键则可交还 VS Code。Mayoi 没有逐键兼容项；`vimCtrlKeys` 仅控制它自己的 Ctrl 键组，普通全局快捷键仍用 `keybindings.json`。 |
| `vim.useSystemClipboard: false` | Mayoi 原生未命名寄存器与系统剪贴板联动；本改动不改变它。可显式用命名寄存器操作以避免写系统剪贴板，例如 `"ayy` / `"ap`。 |
| EasyMotion、VSpaceCode | 没有移植：未发现原生等价的目标提示字母或 VSpaceCode 的层级菜单。Mayoi 命令面板和 Leader 直达是不同的操作。 |
| Hocus Pocus、Abracadabra | 未发现等价的创建函数/变量、重命名和提取重构流程；不绑定相似名称或声称等价。 |
| 新建、保存、格式化、Git | Mayoi 有保存、格式化、Git stage/unstage/commit 和打开变更等命令，作用域不一定等同 VS Code（例如 stage 文件与 stage 某个变更块不同）。示例只绑定浏览。未启用清理、提交和其他会改内容的操作。 |
| `vim.sneak` / `vim.foldfix` | 未发现同名兼容开关；不导入。 |

VSCodeVim 源码依据：[归一化](https://github.com/VSCodeVim/Vim/blob/b0b87e73a6e049042a852950d6649fb6f9e6aa2e/src/configuration/notation.ts)、[重复处理](https://github.com/VSCodeVim/Vim/blob/b0b87e73a6e049042a852950d6649fb6f9e6aa2e/src/configuration/validators/remappingValidator.ts)、[handleKeys](https://github.com/VSCodeVim/Vim/blob/b0b87e73a6e049042a852950d6649fb6f9e6aa2e/src/configuration/configuration.ts)。

## 验收记录

| 场景 | 结果 |
| --- | --- |
| 普通 `H/L/J/K` | 自动通过：缩进、尾随空格、纵向计数与文件边界。 |
| 可视 `H/L/J/K` | 自动通过：移动选区的活动端、保留起点；行可视模式验证了 `J` 扩展整行。 |
| 操作符 `H/L` | 自动通过：删除范围、计数、撤销；`fH/fJ` 仍接收原生字符参数。 |
| 插入 `jj` | 自动通过：普通键事件、单键、超时、不匹配、同帧两次提交、粘贴文本、Esc、撤销和重做。另用 Linux 的真实 GTK/X11 窗口和键盘事件检查快速 `jj`、超时后仍插入两个 `j`、`H/L` 到非空字符，比较保存后的文件内容。 |
| 输入法 | 自动模拟预编辑与提交，测试中文候选、ASCII 候选及同帧预编辑/提交不被当作 `jj`。未在真实 macOS 简体拼音、Windows IME 或 Linux Fcitx/IBus 会话中验收。 |
| Leader | 自动通过：快速打开、项目搜索、源码管理、取消、超时、无效按键和前缀冲突。 |
| 配置关停／错误 | 自动通过：原生 `J` 恢复、字面 `jj` 正常输入、非递归、未知命令、重复/无效配置保留上一版。 |
| 已有截图测试 | 云 Linux 上 `TestVimBadgeShowsOneMode` 的像素检查不通过，未改动的基线同样在相同坐标失败。 |

## 复跑与更新上游

```sh
go test -short -run '^TestVimMap' ./cmd/mayoi
go test -short ./internal/settings
sh scripts/lint.sh
```

建议用开发版打开临时文本，包含缩进、行尾空格和 12 行以上内容。检查普通/可视和操作符结果，再试插入 `jj`、等待后再按 `j`、`jx`、单独 Esc 和中文输入法提交。不要用重要文件试键。

Fork 的 `main` 保持用于同步上游。将上游加为 `upstream`（若尚未添加），先从 `upstream/main` 建临时分支或工作树，再试 rebase 本功能分支或 cherry-pick 功能提交，重新跑上面的验收。不需要把官方应用的设置或扩展复制进仓库。
