@echo off
chcp 65001 >nul
cd /d "%~dp0"
title XTTS-v2 server (Party JukeBox)
set "TTS_HOME=%~dp0model"
if not exist ".venv\Scripts\python.exe" (
  echo XTTS is nog niet geinstalleerd. Start eerst installeer-xtts.bat.
  pause
  exit /b 1
)
echo Normaal start de jukebox deze server zelf. Dit venster is voor handmatig testen.
".venv\Scripts\python.exe" xtts_server.py %*
pause
