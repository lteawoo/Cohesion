@echo off
setlocal
set "COHESION_STOP_BINARY=%~dp0cohesion.exe"
set "COHESION_STOP_PID_FILE=%~dp0cohesion.pid"
if defined COHESION_RUNTIME_ROOT set "COHESION_STOP_PID_FILE=%COHESION_RUNTIME_ROOT%\cohesion.pid"
powershell -NoProfile -NonInteractive -Command ^
  "$ErrorActionPreference='Stop'; $file=$env:COHESION_STOP_PID_FILE;" ^
  "if (!(Test-Path -LiteralPath $file)) { Write-Output 'Cohesion has no PID file.'; exit 0 };" ^
  "$value=(Get-Content -LiteralPath $file -Raw).Trim(); if ($value -notmatch '^[1-9][0-9]*$') { throw 'Invalid Cohesion PID file.' };" ^
  "$app=Get-Process -Id ([int]$value) -ErrorAction SilentlyContinue;" ^
  "if (!$app) { Write-Output 'Cohesion has already stopped.'; exit 0 };" ^
  "$null=$app.Handle; if ($app.Path -ne $env:COHESION_STOP_BINARY) { throw 'PID belongs to a different installation or process.' };" ^
  "if (!$app.CloseMainWindow() -or !$app.WaitForExit(10000)) { $app.Kill(); $app.WaitForExit() }; Write-Output 'Cohesion stopped.'"
exit /b %errorlevel%
