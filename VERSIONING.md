# 版本管理（二次开发）

本项目跟踪上游 [RuoJi6/ARTEX](https://github.com/RuoJi6/ARTEX)，二次开发在
[stu0lea/ARTEX-PRO-MAX](https://github.com/stu0lea/ARTEX-PRO-MAX) 上进行。

## 版本号

- `v0.3.35` 与上游保持完全一致：标签指向上游同一提交。
- `v0.3.36`–`v0.3.39` 的标签指向「对应上游版本 + 本仓库修复」的提交：Release 说明
  保留上游原文并追加「本仓库二次开发」小节，程序包即该提交的构建结果。
- 首个二次开发功能版本是 `v0.3.40`，以 `v0.3.39`（`main` @ `c556195`）为基线。
  此后按自己的节奏递增：常规发布 `v0.3.41`、`v0.3.42`…；改动跨度大时升次版本号，
  如 `v0.4.0`。
- 上游基线写在 tag 注记里，例如：

  ```bash
  git tag -a v0.3.40 -m "ARTEX fork v0.3.40: first fork release" -m "upstream base: v0.3.39 / main @ c556195"
  ```

当前版本线：

| 标签 | 说明 |
| --- | --- |
| `v0.3.35` | 上游版本，标签保持原样 |
| `v0.3.36`–`v0.3.39` | 上游版本 + 本仓库修复（沙箱网关回退、ZIP 步骤截图查找、中文文件名按 rune 截断） |
| `v0.3.40` | 首个二次开发版本：千问服务端搜索、DOCX 报告、Interactsh、沙箱 MCP、Release 工作流等 |

## 标签对应的提交

| 标签 | 提交 | 内容 |
| --- | --- | --- |
| `v0.3.36` | `f6660d1` | 上游 `v0.3.36` + 沙箱网桥回退、ZIP 截图查找、中文文件名截断、部署健康检查修复 |
| `v0.3.37` | `7833795` | 上游 `v0.3.37` + 沙箱网桥回退、ZIP 截图查找、中文文件名截断 |
| `v0.3.38` | `2766316` | 上游 `v0.3.38` + 同上三项修复 |
| `v0.3.39` | `06fa4ec` | 上游 `v0.3.39` + 同上三项修复 |

`v0.3.36` 的提交是 2026-12-08 建立 `dev` 主线时的原始合并提交；`v0.3.37`–`v0.3.39`
的提交是把当时那批修复按同一顺序重放到对应上游版本之上生成的，因为 12-09 的 rebase
把原始 `dev` 历史替换掉了。三个版本包含的修复内容完全一致，只是基线不同。

## 二次开发时间线

| 时间 | 分支 | 内容 |
| --- | --- | --- |
| 2026-12-06 19:48 | 新建 `codex/fix-sandbox-proxy-and-export-images` | 沙箱网关关闭时回退网桥网关；ZIP 导出查找 `tasks/` 截图；中文文件名按 rune 截断并防切片 panic |
| 2026-12-08 01:31 | `dev` → `dev-0.3.36` | 从 `main` 建立二次开发主线，合入上述沙箱与导出修复 |
| 2026-12-09 | `dev-0.3.36` | 将二次开发提交 rebase 到上游 `c556195`（含 `v0.3.39` 主线） |
| 2026-12-10 03:33 | `dev-0.3.36` → `dev-0.3.39` | Word/DOCX 报告基础、Interactsh OAST、沙箱 MCP 工具链与报告截图 |
| 2026-12-11 | `dev-0.3.39` | DOCX 导出完善：内嵌模板、追加步骤截图、内联证据报文、恢复备注字段 |
| 2026-12-14 | `dev-0.3.39` | 千问服务端联网搜索、报告截图确定性修复、Release 工作流与本仓库在线更新 |
| 2026-12-14 | `dev-0.3.39` → `main` | `main` 固定为二次开发主线，上游镜像独立为 `upstream-main` |

## 分支

| 分支 | 用途 |
| --- | --- |
| `main` | 二次开发主线，始终是最新代码，默认分支 |
| `upstream-main` | 上游镜像，只快进到 `upstream/main`，不在其上提交 |
| `feat/*`、`fix/*` | 从 `main` 拉出的短期分支，通过 PR 回合 |

上游有更新时，只合并 `upstream/main`：

```bash
git fetch upstream main --no-tags
git switch main
git merge upstream/main
git push origin upstream/main:upstream-main
```

## 同步注意

- 只跟 `upstream/main`，不要 `--tags`。本仓库 `v0.3.36` 起的标签都是二开标签，
  上游同名标签只导入到 `refs/upstream-tags/` 备份命名空间，不要重复导入。
- 本机保留了上游标签备份（`refs/upstream-tags/v0.3.*`，不随 push 上传），需要
  对照某个正式版时直接引用，例如 `git diff refs/upstream-tags/v0.3.39`。
- 需要补拉上游某条历史标签时，指定到备份命名空间，避免覆盖本仓库标签：

  ```bash
  git fetch upstream +refs/tags/v0.3.39:refs/upstream-tags/v0.3.39
  ```

## 发布

1. 在 `CHANGELOG.md` 顶部新增版本小节，首行写明上游基线。
2. 打带注记标签并推送：

   ```bash
   git tag -a v0.3.40 -m "ARTEX fork v0.3.40: first fork release"
   git push origin v0.3.40
   ```

3. `.github/workflows/release.yml` 会构建五个平台的程序包与 Docker 镜像，并发布
   GitHub Release。发布标签必须是纯三段式，四段式或带后缀的标签会被拒绝。
