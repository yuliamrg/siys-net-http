<#
.SYNOPSIS
    Compila el binario Go de la CLI en bin\siys.exe con el commit y la fecha del build.
.DESCRIPTION
    Es el binario que ejecuta el lanzador del harness (skill siys-cli, invoke_siys.ps1) cuando
    SIYS_ENGINE es "go" (valor por defecto desde la versión 1.0.0). Ejecutarlo después de cada
    git pull. No modifica PATH ni configuración global.
#>
[CmdletBinding()]
param(
    [string]$Output = (Join-Path $PSScriptRoot '..\bin\siys.exe')
)
$ErrorActionPreference = 'Stop'
$root = Resolve-Path (Join-Path $PSScriptRoot '..')
Push-Location $root
try {
    $commit = (git rev-parse --short HEAD).Trim()
    if (git status --porcelain) { $commit = "$commit-dirty" }
    $date = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
    $module = 'github.com/yuliamrg/siys-net-http/internal/version'
    $ldflags = "-s -w -X $module.Commit=$commit -X $module.Date=$date"
    go build -trimpath -ldflags $ldflags -o $Output ./cmd/siys
    if ($LASTEXITCODE -ne 0) { throw "go build falló con código $LASTEXITCODE." }
    $version = & $Output --version
    Write-Output "Compilado $Output (versión $version, commit $commit)."
} finally {
    Pop-Location
}
