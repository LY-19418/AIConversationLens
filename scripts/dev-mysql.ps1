# dev-mysql.ps1
# 项目本地 MySQL 8 开发实例管理器（只用于 D:\code\AIConversationLens 的 127.0.0.1:3307）
#
# 用法（Windows PowerShell 5.1 与 PowerShell 7 均可）：
#   powershell -ExecutionPolicy Bypass -File scripts\dev-mysql.ps1 init
#   powershell -ExecutionPolicy Bypass -File scripts\dev-mysql.ps1 start
#   powershell -ExecutionPolicy Bypass -File scripts\dev-mysql.ps1 stop
#   powershell -ExecutionPolicy Bypass -File scripts\dev-mysql.ps1 status
#   powershell -ExecutionPolicy Bypass -File scripts\dev-mysql.ps1 reset
#   powershell -ExecutionPolicy Bypass -File scripts\dev-mysql.ps1 migrate [-To 0004]
#
# 约定（docs/11 G0-01、AGENTS.md §1）：
#   - 二进制：D:\builder\MySQL80\bin\mysqld.exe / mysql.exe / mysqladmin.exe
#   - datadir：<项目根>\.dev\mysql-data
#   - 端口：3307，只绑 127.0.0.1；root 空密码；库 ai_lens_dev
#   - 日志：.dev\mysql.log；PID：.dev\mysql.pid；配置：.dev\my.ini
#   - 绝不复用、绝不停止 3306 的系统 MySQL 服务：所有启停都按 datadir 识别进程。
#
# 安全说明：
#   - 本脚本只操作 datadir 指向本项目 .dev\mysql-data 的 mysqld 进程。
#   - stop 会二次校验进程命令行包含本项目 datadir，校验失败即拒绝。
#   - reset 会物理删除 .dev\mysql-data（仅限本项目目录），之后重新初始化。

[CmdletBinding()]
param(
  [Parameter(Position = 0)]
  [ValidateSet('init', 'start', 'stop', 'status', 'reset', 'migrate')]
  [string]$Action = 'status',

  # 仅 migrate 使用：应用到哪个版本（含）。M1 为 0004；9001 等 M1.5 文件不会被应用。
  [string]$To = '0004'
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2.0

# 控制台按 UTF-8 输出，避免中文提示在中文 Windows 代码页下变成乱码。
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
} catch {
  # 某些宿主不允许改编码，忽略即可。
}

# ---------- 常量 ----------
$ProjectRoot  = Split-Path -Parent $PSScriptRoot
$MySQLHome    = 'D:\builder\MySQL80'
$MysqldExe    = Join-Path $MySQLHome 'bin\mysqld.exe'
$MysqlExe     = Join-Path $MySQLHome 'bin\mysql.exe'
$MysqlAdminExe = Join-Path $MySQLHome 'bin\mysqladmin.exe'

$DevDir       = Join-Path $ProjectRoot '.dev'
$DataDir      = Join-Path $DevDir 'mysql-data'
$IniFile      = Join-Path $DevDir 'my.ini'
$LogFile      = Join-Path $DevDir 'mysql.log'
$PidFile      = Join-Path $DevDir 'mysql.pid'
$MigrationsDir = Join-Path $ProjectRoot 'backend\migrations'

$Port         = 3307
$BindAddress  = '127.0.0.1'
$Database     = 'ai_lens_dev'
$MySqlUser    = 'root'

$MysqlArgs = @(
  '--protocol=TCP',
  '-h', $BindAddress,
  '-P', [string]$Port,
  '-u', $MySqlUser,
  '--default-character-set=utf8mb4',
  '--batch'
)

# ---------- 小工具 ----------
function Write-Step([string]$Text) {
  Write-Host ("==> " + $Text) -ForegroundColor Cyan
}

function Write-Ok([string]$Text) {
  Write-Host ("    " + $Text) -ForegroundColor Green
}

function Get-Tail([string]$Path, [int]$Lines = 20) {
  if (Test-Path -LiteralPath $Path) {
    return (Get-Content -LiteralPath $Path -Tail $Lines -ErrorAction SilentlyContinue)
  }
  return @()
}

function Assert-Environment {
  if ($Port -eq 3306) {
    throw '拒绝执行：本脚本禁止使用 3306（系统 MySQL 实例）。'
  }
  foreach ($exe in @($MysqldExe, $MysqlExe)) {
    if (-not (Test-Path -LiteralPath $exe)) {
      throw ("找不到 MySQL 可执行文件：" + $exe)
    }
  }
}

# 判断某进程命令行是否属于本项目实例（datadir 或 my.ini 任一命中）。
# 这是“不碰 3306”的核心：识别依据是命令行里的本项目路径，不是进程名。
function Test-IsProjectInstance([string]$CommandLine) {
  if (-not $CommandLine) { return $false }
  $cmp = [System.StringComparison]::OrdinalIgnoreCase
  if ($CommandLine.IndexOf($DataDir, $cmp) -ge 0) { return $true }
  if ($CommandLine.IndexOf($IniFile, $cmp) -ge 0) { return $true }
  return $false
}

# 返回本项目实例的 mysqld 进程（CimInstance），否则 $null。
# 优先用 mysqld 自己写的 pid-file（Windows 上启动器会再派生一个真实 server 进程）。
function Get-ProjectMysqld {
  if (Test-Path -LiteralPath $PidFile) {
    $raw = Get-Content -LiteralPath $PidFile -Raw -ErrorAction SilentlyContinue
    $serverPid = 0
    if ($raw -and [int]::TryParse($raw.Trim(), [ref]$serverPid)) {
      $byPid = Get-CimInstance Win32_Process -Filter ("ProcessId = " + [string]$serverPid) -ErrorAction SilentlyContinue
      if ($byPid -and $byPid.Name -eq 'mysqld.exe' -and (Test-IsProjectInstance ([string]$byPid.CommandLine))) {
        return $byPid
      }
    }
  }

  $procs = Get-CimInstance Win32_Process -Filter "Name = 'mysqld.exe'" -ErrorAction SilentlyContinue
  if (-not $procs) { return $null }
  foreach ($p in @($procs)) {
    if (Test-IsProjectInstance ([string]$p.CommandLine)) {
      return $p
    }
  }
  return $null
}

function Get-PortOwner([int]$PortNumber) {
  $conn = Get-NetTCPConnection -LocalPort $PortNumber -State Listen -ErrorAction SilentlyContinue
  if (-not $conn) { return $null }
  $owningPid = @($conn)[0].OwningProcess
  return (Get-CimInstance Win32_Process -Filter ("ProcessId = " + [string]$owningPid) -ErrorAction SilentlyContinue)
}

function Assert-PortAvailable {
  $owner = Get-PortOwner $Port
  if ($owner) {
    if (-not (Test-IsProjectInstance ([string]$owner.CommandLine))) {
      throw ("端口 " + $Port + " 已被其他进程占用（PID " + $owner.ProcessId + "，" + $owner.Name + "）。为避免影响别的实例，拒绝启动。")
    }
  }
}

function Write-MyIni {
  $datadirUnix = $DataDir.Replace('\', '/')
  $basedirUnix = $MySQLHome.Replace('\', '/')
  $logUnix     = $LogFile.Replace('\', '/')
  $pidUnix     = $PidFile.Replace('\', '/')

  $lines = @(
    '# Generated by scripts/dev-mysql.ps1. Local dev only: 3307, bound to 127.0.0.1.',
    '[mysqld]',
    ('basedir=' + $basedirUnix),
    ('datadir=' + $datadirUnix),
    ('port=' + $Port),
    ('bind-address=' + $BindAddress),
    'mysqlx=0',
    'character-set-server=utf8mb4',
    'collation-server=utf8mb4_0900_ai_ci',
    "default-time-zone='+00:00'",
    ('log-error=' + $logUnix),
    ('pid-file=' + $pidUnix),
    'skip-log-bin',
    'max_connections=100',
    '',
    '[client]',
    ('host=' + $BindAddress),
    ('port=' + $Port),
    ('user=' + $MySqlUser)
  )
  Set-Content -LiteralPath $IniFile -Value $lines -Encoding ASCII
}

# 执行一段 SQL；失败抛错（不打印 SQL 正文，避免把用户数据带进日志）。
function Invoke-Sql([string]$Sql, [string]$DbName = $Database) {
  $cliArgs = @()
  $cliArgs += $MysqlArgs
  $cliArgs += @('-e', $Sql)
  if ($DbName) { $cliArgs += $DbName }

  $output = & $MysqlExe @cliArgs
  if ($LASTEXITCODE -ne 0) {
    throw ("SQL 执行失败（库 " + $DbName + "，退出码 " + $LASTEXITCODE + "）")
  }
  return $output
}

# 用 mysql 客户端的 source 命令执行 .sql 文件：文件按原始 UTF-8 字节读入，
# 不经过 PowerShell 管道的编码转换（管道在中文 Windows 上会把中文变成 '?'）。
function Invoke-SqlFile([string]$Path, [string]$DbName = $Database) {
  $sourcePath = $Path.Replace('\', '/')
  $cliArgs = @()
  $cliArgs += $MysqlArgs
  $cliArgs += @('-e', ('source "' + $sourcePath + '"'))
  $cliArgs += $DbName

  & $MysqlExe @cliArgs
  if ($LASTEXITCODE -ne 0) {
    throw ("迁移文件执行失败：" + (Split-Path -Leaf $Path) + "（退出码 " + $LASTEXITCODE + "）")
  }
}

function Test-ServerReady {
  $cliArgs = @()
  $cliArgs += $MysqlArgs
  $cliArgs += @('--connect-timeout=2', '-e', 'SELECT 1')
  & $MysqlExe @cliArgs 1>$null 2>$null
  return ($LASTEXITCODE -eq 0)
}

function Wait-ServerReady([int]$TimeoutSeconds = 90) {
  $deadline = (Get-Date).AddSeconds($TimeoutSeconds)
  while ((Get-Date) -lt $deadline) {
    if (Test-ServerReady) { return $true }
    Start-Sleep -Milliseconds 500
  }
  return $false
}

function Ensure-Database {
  $sql = "CREATE DATABASE IF NOT EXISTS ``" + $Database + "`` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
  Invoke-Sql $sql '' | Out-Null
  Write-Ok ("数据库就绪：" + $Database)
}

function Initialize-DataDir {
  New-Item -ItemType Directory -Force -Path $DevDir | Out-Null
  Write-MyIni

  if (Test-Path -LiteralPath (Join-Path $DataDir 'mysql')) {
    Write-Ok ("datadir 已初始化，跳过：" + $DataDir)
    return
  }

  if (Test-Path -LiteralPath $DataDir) {
    $entries = @(Get-ChildItem -LiteralPath $DataDir -Force -ErrorAction SilentlyContinue)
    if ($entries.Count -gt 0) {
      throw ("datadir 存在但不是有效的 MySQL 数据目录，拒绝覆盖：" + $DataDir + "（可先执行 reset）")
    }
  }
  New-Item -ItemType Directory -Force -Path $DataDir | Out-Null

  Write-Step ("初始化 datadir（root 空密码）：" + $DataDir)
  $initArgs = @(("--defaults-file=" + $IniFile), '--initialize-insecure')
  & $MysqldExe @initArgs 1>$null 2>$null
  if ($LASTEXITCODE -ne 0) {
    Write-Host '--- mysql.log 末尾 ---' -ForegroundColor Yellow
    Get-Tail $LogFile 40 | ForEach-Object { Write-Host $_ }
    throw '初始化失败，请查看上方日志与 .dev\mysql.log'
  }
  if (-not (Test-Path -LiteralPath (Join-Path $DataDir 'mysql'))) {
    throw '初始化未生成系统库，请查看 .dev\mysql.log'
  }
  Write-Ok '初始化完成'
}

function Start-Server {
  $existing = Get-ProjectMysqld
  if ($existing) {
    Write-Ok ("已在运行（PID " + $existing.ProcessId + "）")
    if (-not (Wait-ServerReady 10)) {
      throw '进程存在但连接不上，请查看 .dev\mysql.log 或执行 stop 后重试'
    }
    Ensure-Database
    return
  }

  Assert-PortAvailable
  if (-not (Test-Path -LiteralPath (Join-Path $DataDir 'mysql'))) {
    throw 'datadir 尚未初始化，请先执行 init'
  }
  if (-not (Test-Path -LiteralPath $IniFile)) {
    Write-MyIni
  }

  Write-Step ("启动 mysqld（" + $BindAddress + ":" + $Port + "）")
  Start-Process -FilePath $MysqldExe -ArgumentList ("--defaults-file=" + $IniFile) -WindowStyle Hidden | Out-Null

  if (-not (Wait-ServerReady 90)) {
    Write-Host '--- mysql.log 末尾 ---' -ForegroundColor Yellow
    Get-Tail $LogFile 40 | ForEach-Object { Write-Host $_ }
    throw '启动超时。若端口被占用或 datadir 被锁，见 .dev\mysql.log'
  }
  $server = Get-ProjectMysqld
  if ($server) {
    Write-Ok ("mysqld 已就绪（PID " + $server.ProcessId + "）")
  } else {
    Write-Ok 'mysqld 已就绪'
  }
  Ensure-Database
}

function Stop-Server {
  $proc = Get-ProjectMysqld
  if (-not $proc) {
    if (Test-Path -LiteralPath $PidFile) {
      Remove-Item -LiteralPath $PidFile -Force -ErrorAction SilentlyContinue
    }
    Write-Ok '未运行（未发现本项目 datadir 的 mysqld 进程）'
    return
  }

  Write-Step ("停止 mysqld（PID " + $proc.ProcessId + "）")
  if (Test-Path -LiteralPath $MysqlAdminExe) {
    $adminArgs = @('--protocol=TCP', '-h', $BindAddress, '-P', [string]$Port, '-u', $MySqlUser, '--connect-timeout=5', 'shutdown')
    & $MysqlAdminExe @adminArgs 1>$null 2>$null
  } else {
    Invoke-Sql 'SHUTDOWN' | Out-Null
  }

  $deadline = (Get-Date).AddSeconds(30)
  while ((Get-Date) -lt $deadline) {
    if (-not (Get-ProjectMysqld)) { break }
    Start-Sleep -Milliseconds 300
  }

  $still = Get-ProjectMysqld
  if ($still) {
    Write-Host '    mysqladmin 未在 30 秒内关闭，按下方 PID 结束（已确认是本项目实例）' -ForegroundColor Yellow
    Stop-Process -Id $still.ProcessId -Force
    Start-Sleep -Milliseconds 800
  }

  if (Test-Path -LiteralPath $PidFile) {
    Remove-Item -LiteralPath $PidFile -Force -ErrorAction SilentlyContinue
  }
  Write-Ok '已停止'
}

function Show-Status {
  Write-Host ''
  Write-Host 'AI Conversation Lens · 本地 MySQL（3307）' -ForegroundColor White
  Write-Host ("  datadir : " + $DataDir)
  Write-Host ("  ini     : " + $IniFile)
  Write-Host ("  log     : " + $LogFile)
  Write-Host ("  pid     : " + $PidFile)
  Write-Host ("  端口    : " + $BindAddress + ":" + $Port + "（只绑本机）")
  Write-Host ''

  $proc = Get-ProjectMysqld
  $owner = Get-PortOwner $Port

  if ($proc) {
    Write-Ok ("进程：运行中（PID " + $proc.ProcessId + "）")
  } else {
    Write-Host '    进程：未运行' -ForegroundColor Yellow
  }

  if ($owner) {
    Write-Host ("    端口 " + $Port + "：监听中（PID " + $owner.ProcessId + "，" + $owner.Name + "）")
    if (-not $proc) {
      Write-Host '    注意：该监听进程不是本项目 datadir 的实例，不要把本脚本指向它。' -ForegroundColor Yellow
    }
  } else {
    Write-Host ("    端口 " + $Port + "：未监听")
  }

  if ($proc -and (Test-ServerReady)) {
    Write-Ok '连接：可用（root，空密码）'
    try {
      $dbRow = Invoke-Sql ("SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='" + $Database + "';") ''
      if (@($dbRow).Count -gt 1) {
        $tables = Invoke-Sql ("SELECT COUNT(*) AS table_count FROM information_schema.TABLES WHERE TABLE_SCHEMA='" + $Database + "';") ''
        Write-Ok ("库 " + $Database + "：存在；表数量 " + (@($tables)[1]) + "（12 业务表 + schema_migrations）")
        $seed = Invoke-Sql ("SELECT CONCAT('users=', (SELECT COUNT(*) FROM users), ' platforms=', (SELECT COUNT(*) FROM platforms), ' categories=', (SELECT COUNT(*) FROM categories)) AS seed;") $Database
        if (@($seed).Count -gt 1) {
          Write-Host ("    种子：" + @($seed)[1])
        }
      } else {
        Write-Host ("    库 " + $Database + "：不存在（执行 start 或 migrate 会自动创建）") -ForegroundColor Yellow
      }
    } catch {
      Write-Host ("    查询库状态失败：" + $_.Exception.Message) -ForegroundColor Yellow
    }
  } elseif ($proc) {
    Write-Host '    连接：不可用（进程在但 mysql 客户端连不上）' -ForegroundColor Yellow
  }
}

function Get-MigrationFiles {
  if (-not (Test-Path -LiteralPath $MigrationsDir)) {
    throw ("找不到迁移目录：" + $MigrationsDir)
  }
  $limit = 0
  if (-not [int]::TryParse($To, [ref]$limit)) {
    throw ("-To 必须是 4 位版本号，如 0004；收到：" + $To)
  }

  $files = Get-ChildItem -LiteralPath $MigrationsDir -Filter '*.up.sql' -File |
    Sort-Object Name

  $result = @()
  foreach ($f in $files) {
    if ($f.Name -notmatch '^(\d{4})_') { continue }
    $version = $Matches[1]
    $number = [int]$version
    if ($number -ge 9000) { continue }        # M1.5 预留（9001_*）永不自动执行
    if ($number -gt $limit) { continue }
    $result += $f
  }
  if ($result.Count -eq 0) {
    throw ("在 " + $MigrationsDir + " 未找到可执行迁移（<= " + $To + "）")
  }
  return $result
}

function Invoke-Migrate {
  Start-Server

  $metaSql = "CREATE TABLE IF NOT EXISTS schema_migrations (" +
             "version VARCHAR(64) NOT NULL COMMENT '迁移版本号，如 0001', " +
             "applied_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) COMMENT '应用时刻（UTC）', " +
             "checksum CHAR(64) NOT NULL COMMENT '文件 sha256（小写）', " +
             "PRIMARY KEY (version)" +
             ") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='迁移版本记录；由后端 cmd/migrate 维护';"
  Invoke-Sql $metaSql | Out-Null

  $applied = @{}
  $rows = Invoke-Sql 'SELECT version, checksum FROM schema_migrations;'
  foreach ($line in @($rows)) {
    if ($line -match '^(\d{4})\t([0-9a-f]{64})$') {
      $applied[$Matches[1]] = $Matches[2]
    }
  }

  $files = Get-MigrationFiles
  $count = 0
  foreach ($file in $files) {
    if ($file.Name -notmatch '^(\d{4})_') { continue }
    $version = $Matches[1]
    $checksum = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()

    if ($applied.ContainsKey($version)) {
      if ($applied[$version] -ne $checksum) {
        throw ("迁移 " + $file.Name + " 已应用但文件内容已变化（checksum 不一致）。请勿改已应用的迁移，改用新版本文件。")
      }
      Write-Ok ("跳过 " + $file.Name + "（已应用）")
      continue
    }

    Write-Step ("应用 " + $file.Name)
    Invoke-SqlFile $file.FullName
    $insert = "INSERT INTO schema_migrations (version, checksum) VALUES ('" + $version + "', '" + $checksum + "');"
    Invoke-Sql $insert | Out-Null
    $applied[$version] = $checksum
    $count++
  }

  Write-Ok ("完成：本次应用 " + $count + " 个迁移；当前版本 " + $To)
}

# ---------- 动作 ----------
switch ($Action) {
  'init' {
    Assert-Environment
    Initialize-DataDir
    Start-Server
    Write-Host ''
    Write-Host '下一步：powershell -ExecutionPolicy Bypass -File scripts\dev-mysql.ps1 migrate' -ForegroundColor White
  }
  'start' {
    Assert-Environment
    Start-Server
  }
  'stop' {
    Assert-Environment
    Stop-Server
  }
  'status' {
    Assert-Environment
    Show-Status
  }
  'reset' {
    Assert-Environment
    $devFull = [System.IO.Path]::GetFullPath($DevDir)
    $dataFull = [System.IO.Path]::GetFullPath($DataDir)
    if (-not $dataFull.StartsWith($devFull + [System.IO.Path]::DirectorySeparatorChar, [System.StringComparison]::OrdinalIgnoreCase)) {
      throw ("拒绝删除不在 .dev 下的目录：" + $dataFull)
    }
    Write-Step '重置开发库（删除 .dev\mysql-data 后重新初始化）'
    Stop-Server
    if (Test-Path -LiteralPath $DataDir) {
      Remove-Item -LiteralPath $DataDir -Recurse -Force
    }
    foreach ($f in @($LogFile, $PidFile, $IniFile)) {
      if (Test-Path -LiteralPath $f) { Remove-Item -LiteralPath $f -Force -ErrorAction SilentlyContinue }
    }
    Initialize-DataDir
    Start-Server
    Write-Host ''
    Write-Host '空库已就绪（未应用迁移）。执行 migrate 建表与种子。' -ForegroundColor White
  }
  'migrate' {
    Assert-Environment
    Invoke-Migrate
  }
}
