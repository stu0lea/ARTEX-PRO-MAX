# 版本管理（二次开发）

本项目跟踪上游 [RuoJi6/ARTEX](https://github.com/RuoJi6/ARTEX)，二次开发在
[stu0lea/RuoJi6-ARTEX](https://github.com/stu0lea/RuoJi6-ARTEX) 上进行。

## 版本号

- 二次开发版本线从分叉点 `v0.3.35` 起算，之后按自己的节奏递增：常规发布
  `v0.3.36`、`v0.3.37`…；改动跨度大时升次版本号，如 `v0.4.0`。
- 版本号是本项目自己的计数。上游标签不再导入本仓库，所以本仓库的 `v0.3.36`
  与上游同名标签没有对应关系，真实基线以 `CHANGELOG.md` 和 tag 注记为准。
- 上游基线写在 tag 注记的第一句，例如：

  ```bash
  git tag -a v0.3.36 -m "upstream main @ c556195 (v0.3.39+c556195)"
  ```

当前已发布版本：

| 标签 | 说明 |
| --- | --- |
| `v0.3.36` | Word 报告、Interactsh OAST 与沙箱 MCP 工具 |
| `v0.3.37` | DOCX 导出完善、模板资源与步骤截图 |
| `v0.3.38` | 千问服务端联网搜索 |
| `v0.3.39` | 报告截图确定性修复、Release 工作流与 Docker 镜像发布 |

下一个版本从 `v0.3.40` 开始。

## 分支

| 分支 | 用途 |
| --- | --- |
| `main` | 上游镜像，只快进到 `upstream/main`，不在其上提交 |
| `dev-0.3.39` | 二次开发主线 |
| `feat/*`、`fix/*` | 从开发主线拉出的短期分支，通过 PR 回合 |

上游有更新时，只合并 `upstream/main`：

```bash
git fetch upstream main --no-tags
git merge upstream/main
```

## 同步注意

- 只跟 `upstream/main`，不要 `--tags`：上游标签会占用你正在使用的 `v0.3.x`
  号段，同一仓库里两个来源的同名标签会互相阻碍。
- 本机保留了改造前的上游标签备份（`refs/upstream-tags/v0.3.*`，不随 push
  上传），需要对照某个正式版时直接引用，例如
  `git diff refs/upstream-tags/v0.3.39`。
- 需要补拉上游某条历史标签时，指定到备份命名空间即可，不会与发布标签冲突：

  ```bash
  git fetch upstream +refs/tags/v0.3.39:refs/upstream-tags/v0.3.39
  ```

## 发布

1. 在 `CHANGELOG.md` 顶部新增版本小节，首行写明上游基线。
2. 打带注记标签并推送：

   ```bash
   git tag -a v0.3.36 -m "upstream main @ <sha>"
   git push origin v0.3.36
   ```

3. `.github/workflows/release.yml` 会构建五个平台的程序包与 Docker 镜像，并发布
   GitHub Release。发布标签必须是纯三段式，四段式或带后缀的标签会被拒绝。
