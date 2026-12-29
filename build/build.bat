@echo off
rem Builds Laqta.exe. Needs Go 1.27+ from https://go.dev/dl
cd /d "%~dp0.."
go build -trimpath -ldflags "-s -w -H windowsgui" -o Laqta.exe .
pause
