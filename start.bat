@echo off
setlocal

set "ROOT_DIR=%~dp0"

:: Check prerequisites
where go >nul 2>&1 || (echo Error: 'go' is not installed. & exit /b 1)
where python >nul 2>&1 || (echo Error: 'python' is not installed. & exit /b 1)
where node >nul 2>&1 || (echo Error: 'node' is not installed. & exit /b 1)
where npm >nul 2>&1 || (echo Error: 'npm' is not installed. & exit /b 1)

:: Ensure .env / .env.local exist for each module
if not exist "%ROOT_DIR%au_voice_bankapi\.env.local" if exist "%ROOT_DIR%au_voice_bankapi\.env.example" copy "%ROOT_DIR%au_voice_bankapi\.env.example" "%ROOT_DIR%au_voice_bankapi\.env.local" >nul
if not exist "%ROOT_DIR%au_voice_vserver\.env" if exist "%ROOT_DIR%au_voice_vserver\.env.example" (
    copy "%ROOT_DIR%au_voice_vserver\.env.example" "%ROOT_DIR%au_voice_vserver\.env" >nul
    echo Created au_voice_vserver\.env from .env.example (please set SARVAM_API_KEY^).
)
if not exist "%ROOT_DIR%au_voice_vserver\.env.local" if exist "%ROOT_DIR%au_voice_vserver\.env.example" copy "%ROOT_DIR%au_voice_vserver\.env.example" "%ROOT_DIR%au_voice_vserver\.env.local" >nul
if not exist "%ROOT_DIR%auvoice_client\.env.local" if exist "%ROOT_DIR%auvoice_client\.env.example" copy "%ROOT_DIR%auvoice_client\.env.example" "%ROOT_DIR%auvoice_client\.env.local" >nul

echo [1/3] Starting Bank API (http://localhost:8080)...
start "AU Bank API" cmd /k "cd /d "%ROOT_DIR%au_voice_bankapi" && set PORT=8080 && go mod download && go run ."

echo [2/3] Starting Voice Server (http://localhost:8000)...
start "AU Voice Server" cmd /k "cd /d "%ROOT_DIR%au_voice_vserver" && (if not exist .venv python -m venv .venv) && call .venv\Scripts\activate.bat && pip install -q -r requirements.txt && uvicorn main:app --host 0.0.0.0 --port 8000"

echo [3/3] Starting Client (http://localhost:3000)...
start "AU Voice Client" cmd /k "cd /d "%ROOT_DIR%auvoice_client" && (if not exist node_modules npm install) && npm run dev"

echo.
echo All services launched in separate windows:
echo   - Client:       http://localhost:3000
echo   - Voice Server: http://localhost:8000/health
echo   - Bank API:     http://localhost:8080
endlocal
