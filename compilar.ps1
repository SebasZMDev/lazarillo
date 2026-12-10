# Compila lector-web.exe guardando el anterior. Nunca usa el nombre
# lector-web.exe~, porque Go lo borra solo al compilar.
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

$go = (Get-Command go -ErrorAction SilentlyContinue).Source
if (-not $go) { $go = 'C:\Program Files\Go\bin\go.exe' }

$previo = $null
if (Test-Path lector-web.exe) {
    $previo = 'lector-web-{0:yyyyMMdd-HHmmss}.exe~' -f (Get-Date)
    Rename-Item lector-web.exe $previo
}

& $go build -o lector-web.exe .
if ($LASTEXITCODE -ne 0) {
    # Que no quede el proyecto sin binario.
    if ($previo) { Rename-Item $previo lector-web.exe }
    Write-Error 'No compiló; se repuso el binario anterior.'
}
if ($previo) { "Compilado. El anterior quedó en $previo" } else { 'Compilado.' }
