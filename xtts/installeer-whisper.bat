@echo off
chcp 65001 >nul
setlocal
cd /d "%~dp0"
title Whisper installeren (Party JukeBox)
set "UV_INSTALL_DIR=%~dp0uv"
set "UV_PYTHON_INSTALL_DIR=%~dp0python"
set "UV_NO_MODIFY_PATH=1"
set "UV_LINK_MODE=copy"
echo ============================================================
echo   Whisper installeren (meezingteksten automatisch gelijk)
echo ============================================================
echo.
echo  Vereist: XTTS is al geinstalleerd (installeer-xtts.bat).
echo  Whisper komt in dezelfde Python-omgeving en gebruikt de
echo  videokaart. Het model (ca. 460 MB) wordt bij het eerste
echo  gebruik gedownload.
echo.
if not exist ".venv\Scripts\python.exe" (
  echo  XTTS is nog niet geinstalleerd. Draai eerst installeer-xtts.bat.
  pause
  exit /b 1
)
"uv\uv.exe" pip install --python .venv\Scripts\python.exe openai-whisper || goto :fout
".venv\Scripts\python.exe" -c "import whisper;print('Whisper OK')" || goto :fout
echo.
echo  KLAAR. Start de jukebox opnieuw.
pause
exit /b 0
:fout
echo.
echo  Er ging iets mis. Zie de melding hierboven.
pause
exit /b 1
