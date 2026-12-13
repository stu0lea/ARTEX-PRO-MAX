@echo off
rem ARTEX Windows Docker 一键安装脚本（对应 Linux 的 install.sh）
rem
rem 用法：
rem   install.bat              首次安装 / 补全配置并启动 Docker 部署
rem   install.bat /no-start    只准备 .env 与 data 目录，不启动容器
rem
rem 脚本依次执行：
rem   1. 检查 Docker Desktop 与 Docker Compose v2
rem   2. 从 .env.example 生成 .env（已存在则保留，只补全缺失项）
rem   3. 生成 POSTGRES_PASSWORD 与内部令牌，写入 ARTEX_HOST_DATA_DIR
rem   4. 关闭仅 Linux 支持的透明网关配置
rem   5. docker compose up -d 并等待 http://localhost:8787 就绪

chcp 65001 >nul 2>&1
setlocal EnableExtensions DisableDelayedExpansion
cd /d "%~dp0"

echo.
echo   ARTEX Windows Docker 安装
echo   ------------------------------------
echo.

if /i "%~1"=="/?" goto usage
if /i "%~1"=="/help" goto usage
if /i "%~1"=="-h" goto usage
if /i "%~1"=="--help" goto usage

if not exist "docker-compose.yml" (
	echo [artex] 当前目录没有 docker-compose.yml，请在仓库根目录运行 install.bat。
	goto fail
)
if not exist ".env.example" (
	echo [artex] 当前目录没有 .env.example，仓库不完整。
	goto fail
)

where docker >nul 2>&1
if errorlevel 1 (
	echo [artex] 未找到 docker 命令，请先安装 Docker Desktop：https://www.docker.com/products/docker-desktop/
	goto fail
)

docker info >nul 2>&1
if errorlevel 1 (
	echo [artex] Docker 未运行，请先启动 Docker Desktop，等待状态变为 Running 后重试。
	goto fail
)

docker compose version >nul 2>&1
if errorlevel 1 (
	echo [artex] 未检测到 Docker Compose v2，请升级 Docker Desktop。
	goto fail
)
echo [artex] Docker 环境检查通过

echo [artex] 准备 .env 配置...
powershell -NoProfile -ExecutionPolicy Bypass -Command ^
	"$ErrorActionPreference='Stop';" ^
	"$p=Join-Path (Get-Location) '.env';" ^
	"if(-not (Test-Path $p)){ Copy-Item (Join-Path (Get-Location) '.env.example') $p -Force; Write-Host '[artex] 已从 .env.example 生成 .env' };" ^
	"$t=[IO.File]::ReadAllText($p);" ^
	"$root=((Get-Location).Path -replace '\\','/');" ^
	"$changed=New-Object System.Collections.ArrayList;" ^
	"function GetV([string]$n){ $m=[regex]::Match($script:t,('(?m)^'+$n+'=(.*)$')); if($m.Success){$m.Groups[1].Value.Trim()}else{''} };" ^
	"function SetV([string]$n,[string]$v){ $old=GetV $n; $script:t=[regex]::Replace($script:t,('(?m)^'+$n+'=.*$'),($n+'='+$v)); if($script:t -notmatch ('(?m)^'+$n+'=')){ $script:t=$script:t.TrimEnd()+[Environment]::NewLine+$n+'='+$v }; if($old -ne $v){ [void]$script:changed.Add($n) } };" ^
	"$v=GetV 'POSTGRES_PASSWORD'; if(-not $v -or $v -eq 'change-me-please'){ SetV 'POSTGRES_PASSWORD' ([guid]::NewGuid().ToString('N')) };" ^
	"$d=GetV 'ARTEX_HOST_DATA_DIR'; if(-not $d -or $d -eq '/path/to/ARTEX/data'){ SetV 'ARTEX_HOST_DATA_DIR' ($root+'/data') };" ^
	"if(-not (GetV 'ARTEX_DOCKER_PROXY_TOKEN')){ SetV 'ARTEX_DOCKER_PROXY_TOKEN' ([guid]::NewGuid().ToString('N')) };" ^
	"if(-not (GetV 'ARTEX_GATEWAY_TOKEN')){ SetV 'ARTEX_GATEWAY_TOKEN' ([guid]::NewGuid().ToString('N')) };" ^
	"SetV 'COMPOSE_PROFILES' '';" ^
	"SetV 'ARTEX_GATEWAY_ENABLED' 'false';" ^
	"SetV 'ARTEX_SANDBOX_TRANSPARENT' 'false';" ^
	"[IO.File]::WriteAllText($p,$t,[System.Text.UTF8Encoding]::new($false));" ^
	"$u=@($changed | Select-Object -Unique); if($u.Count -eq 0){ Write-Host '[artex] .env 配置已是最新' } else { Write-Host ('[artex] .env 已更新: '+($u -join ', ')) }"
if errorlevel 1 (
	echo [artex] 写入 .env 失败，请检查目录权限或 .env 是否被占用。
	goto fail
)

if not exist "data" mkdir "data"
if not exist "data" (
	echo [artex] 无法创建 data 目录。
	goto fail
)

echo [artex] 校验 compose 配置...
docker compose config --quiet
if errorlevel 1 (
	echo [artex] compose 配置校验失败，请检查上方错误信息与 .env。
	goto fail
)
echo [artex] compose 配置校验通过

if /i "%~1"=="/no-start" (
	echo [artex] 配置已准备完成，未启动容器。需要时运行：docker compose up -d
	exit /b 0
)

echo [artex] 拉取镜像并启动容器...
docker compose up -d
if errorlevel 1 (
	echo [artex] 启动失败。若为镜像拉取超时，请先在 Docker Desktop 的 Settings - Resources - Proxies 配置代理或镜像加速后重试。
	goto fail
)

echo [artex] 等待控制台就绪...
powershell -NoProfile -ExecutionPolicy Bypass -Command "$ok=$false; for($i=0;$i -lt 30;$i++){ try{ $r=Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 'http://127.0.0.1:8787/'; if($r.StatusCode -eq 200){ $ok=$true; break } }catch{}; Start-Sleep -Seconds 2 }; if($ok){ exit 0 } else { exit 1 }"
if errorlevel 1 (
	echo [artex] 容器已启动，但页面未在 60 秒内就绪。
	echo [artex] 查看日志：docker compose logs -f artex
	goto fail
)

echo.
echo   ARTEX 已启动
echo   ------------------------------------
echo   控制台：http://localhost:8787
echo   首次进入 /setup 设置管理员密码
echo   更新：  docker compose pull 然后 docker compose up -d
echo   日志：  docker compose logs -f artex
echo   停止：  docker compose down
echo.
exit /b 0

:usage
echo 用法：
echo   install.bat              首次安装 / 补全配置并启动 Docker 部署
echo   install.bat /no-start    只准备 .env 与 data 目录，不启动容器
exit /b 0

:fail
echo.
echo [artex] 安装未完成。
exit /b 1
