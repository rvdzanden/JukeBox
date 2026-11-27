@echo off
chcp 65001 >nul
setlocal
cd /d "%~dp0"
title XTTS-v2 installeren (Party JukeBox)
set "UV_INSTALL_DIR=%~dp0uv"
set "UV_PYTHON_INSTALL_DIR=%~dp0python"
set "UV_NO_MODIFY_PATH=1"
set "UV_LINK_MODE=copy"
set "TTS_HOME=%~dp0model"

echo ============================================================
echo   XTTS-v2 installeren voor de virtuele DJ
echo ============================================================
echo.
echo  Dit installeert in DEZE map (niets daarbuiten):
echo   - uv + Python 3.11
echo   - PyTorch met CUDA (voor je NVIDIA-videokaart)
echo   - Coqui TTS en het XTTS-v2-model
echo.
echo  Totaal ongeveer 6 GB downloaden. Reken op 10 tot 30 minuten.
echo.
pause

if not exist "uv\uv.exe" (
  echo [1/4] uv downloaden...
  powershell -NoProfile -ExecutionPolicy Bypass -Command "$env:UV_INSTALL_DIR='%~dp0uv'; $env:UV_NO_MODIFY_PATH='1'; irm https://astral.sh/uv/install.ps1 | iex" || goto :fout
) else (
  echo [1/4] uv is al aanwezig.
)

echo [2/4] Python-omgeving maken...
if not exist ".venv\Scripts\python.exe" (
  "uv\uv.exe" venv --python 3.11 .venv || goto :fout
)

echo [3/4] PyTorch (CUDA) en Coqui TTS installeren... dit duurt even.
"uv\uv.exe" pip install --python .venv\Scripts\python.exe torch==2.7.1 torchaudio==2.7.1 --index-url https://download.pytorch.org/whl/cu126 || goto :fout
"uv\uv.exe" pip install --python .venv\Scripts\python.exe coqui-tts==0.28.0 transformers==4.57.6 six || goto :fout

echo.
echo [4/4] XTTS-v2-model downloaden (ca. 1,9 GB).
echo.
echo  Het model valt onder de Coqui Public Model License: alleen
echo  NIET-commercieel gebruik (bijvoorbeeld een eigen feest).
echo  Lees: https://coqui.ai/cpml.txt
echo  Je wordt zo gevraagd of je akkoord gaat: typ y en Enter.
echo.
".venv\Scripts\python.exe" xtts_server.py --download-only || goto :fout
echo ok> .geinstalleerd

echo.
".venv\Scripts\python.exe" -c "import torch;print('GPU:', torch.cuda.get_device_name(0) if torch.cuda.is_available() else 'GEEN - XTTS draait dan op de CPU (traag)')"
echo.
echo ============================================================
echo   KLAAR! Kies in de jukebox: Instellingen ^> Virtuele DJ ^>
echo   Stem-engine: XTTS-v2. De jukebox start de server zelf.
echo ============================================================
pause
exit /b 0

:fout
echo.
echo  Er ging iets mis (zie de melding hierboven). Je kunt dit script
echo  gewoon opnieuw starten; het gaat verder waar het gebleven was.
pause
exit /b 1
