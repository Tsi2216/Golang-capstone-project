$ErrorActionPreference = "Stop"

Write-Host "==> [1/3] Running Go unit and integration tests"
go test ./...

Write-Host "==> [2/3] Checking Swagger drift and spec honesty"
swag init -g cmd/api/main.go -o docs
git diff --exit-code docs
python ./scripts/check_spec_honesty.py

Write-Host "==> [3/3] Full Linux/WSL verification (race + audit + shutdown probe)"
if (Get-Command wsl -ErrorAction SilentlyContinue) {
    $wslPath = (wsl wslpath -u (Get-Location).Path).Trim()
    wsl -d Ubuntu -- bash -c "export PATH=`$HOME/go-sdk/go/bin:`$HOME/go/bin:`$PATH && cd '$wslPath' && bash ./scripts/verify.sh"
} else {
    Write-Host "WSL not found; run bash ./scripts/verify.sh in Git Bash or Linux/macOS for -race, audit.sh, and shutdown_probe.sh"
}
