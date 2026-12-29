#!/bin/sh
# يبني Laqta.exe من لينكس. (على ويندوز استخدم build.bat)
set -e
cd "$(dirname "$0")"
python3 icons.py
llvm-rc /FO app.res app.rc
llvm-cvtres /MACHINE:X64 /OUT:../rsrc_windows_amd64.syso app.res
rm app.res
cd ..
go vet ./... && go test ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o Laqta.exe .
ls -la Laqta.exe
