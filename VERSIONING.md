# 版本管理（二次开发）

本项目跟踪上游 [RuoJi6/ARTEX](https://github.com/RuoJi6/ARTEX)，二次开发在
[stu0lea/ARTEX-PRO-MAX](https://github.com/stu0lea/ARTEX-PRO-MAX) 上进行。

## 版本号

- `v0.3.35`–`v0.3.39` 与上游保持完全一致：标签指向上游同一提交，Release 说明
  使用上游原文，不包含二次开发功能。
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
| `v0.3.35`–`v0.3.39` | 上游版本，标签与说明保持原样 |
| `v0.3.40` | 首个二次开发版本：千问服务端搜索、DOCX 报告、Interactsh、沙箱 MCP、Release 工作流等 |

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

- 只跟 `upstream/main`，不要 `--tags`。本仓库已经保留上游 `v0.3.35`–`v0.3.39`
  标签，后续同名标签不要重复导入。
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
