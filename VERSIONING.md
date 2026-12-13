# 版本管理（二次开发）

本项目跟踪上游 [RuoJi6/ARTEX](https://github.com/RuoJi6/ARTEX)，二次开发在
[stu0lea/RuoJi6-ARTEX](https://github.com/stu0lea/RuoJi6-ARTEX) 上进行。

## 版本号

- 上游标签原样保留，不改名、不移动。
- 二次开发发布使用独立的三段式版本线 `v1.x.y`。首个发布为 `v1.0.0`，其二次开发
  起点是上游 `v0.3.35`，发布基线是上游 `v0.3.39`。
- 合并上游新版本发布次版本号（`v1.1.0`）；自带新功能发布次版本号（`v1.2.0`）；
  缺陷修复发布修订号（`v1.1.1`）。
- 上游基线写在带注记标签的说明和 `CHANGELOG.md` 对应小节的首行，例如：

  ```bash
  git tag -a v1.1.0 -m "upstream base: v0.3.40"
  ```

## 分支

| 分支 | 用途 |
| --- | --- |
| `main` | 上游镜像，只快进到上游标签，不在其上提交 |
| `dev-<上游版本>` | 二次开发主线，例如 `dev-0.3.39` |
| `feat/*`、`fix/*` | 从开发主线拉出的短期分支，通过 PR 回合 |

上游发布新版本时，从上游标签新开一条开发主线，再把上一条主线合进来：

```bash
git fetch upstream --tags
git switch -c dev-0.3.40 v0.3.40
git merge upstream/main   # 上游在发布后还提交过补丁时，先把这些补丁带进来
git merge dev-0.3.39   # 冲突集中在这里处理
```

## 同步注意

- 分支和标签都要拉（`git fetch upstream --tags --prune`）：标签用来标定"基于哪个
  正式版"，分支用来拿发布后的补丁提交。上游的 `main` 在打标签后仍会前进，例如
  `v0.3.39` 之后还有 `c556195`。
- 合并以 `upstream/main` 为准（它包含标签之后的热修复），并在 `CHANGELOG.md`
  写明基线标签，必要时补上额外提交号或 SHA。
- 不要复用上游已用过的版本号（如 `v0.3.40`），否则同仓库内两个来源的同名标签
  无法共存，`git fetch upstream --tags` 会冲突。

## 发布

1. 在 `CHANGELOG.md` 顶部新增版本小节，首行写明上游基线。
2. 打带注记标签并推送：

   ```bash
   git tag -a v1.1.0 -m "upstream base: v0.3.40"
   git push origin v1.1.0
   ```

3. `.github/workflows/release.yml` 会构建五个平台的程序包与 Docker 镜像，并发布
   GitHub Release。发布标签必须是纯三段式，四段式或带后缀的标签会被拒绝。
