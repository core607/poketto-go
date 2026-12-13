# Run a private development instance with its own PostgreSQL cluster.
[CmdletBinding()]
param([switch] $UseBuild)

$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $project 'bin\poketto.exe'
$dev = Join-Path $env:LOCALAPPDATA 'PokettoGo\dev'
$cluster = Join-Path $dev 'pg'
$passwordFile = Join-Path $dev 'pg.pw'
$log = Join-Path $dev 'postgres.log'
$started = $false
$previous = $env:DATABASE_URL, $env:POKETTO_DATA_DIR, $env:POKETTO_ADDR

Push-Location -LiteralPath $project
try {
    Get-Command git, pg_ctl, initdb -CommandType Application | Out-Null
    if (-not $UseBuild) {
        go build -trimpath -o $exe ./cmd/poketto
        if ($LASTEXITCODE) { throw 'Could not build Poketto.' }
    }
    if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) { throw 'Run without -UseBuild to build Poketto first.' }

    if (-not (Test-Path -LiteralPath $dev)) {
        New-Item -ItemType Directory -Path $dev | Out-Null
        $random = [Security.Cryptography.RandomNumberGenerator]::GetBytes(32)
        [IO.File]::WriteAllText($passwordFile, [Convert]::ToHexString($random))
        initdb -D $cluster -U poketto_dev --encoding=UTF8 --locale=C --auth=scram-sha-256 --pwfile=$passwordFile
        if ($LASTEXITCODE) { throw "Could not initialize $cluster." }
    }
    # Never adopt an existing server or replace a missing half of the account data.
    if (-not (Test-Path -LiteralPath (Join-Path $cluster 'PG_VERSION'))) {
        throw "Incomplete development database. Inspect $dev before retrying."
    }
    $password = [IO.File]::ReadAllText($passwordFile).Trim()
    if ($password -cnotmatch '^[A-F0-9]{64}$') { throw 'Invalid development database password file.' }
    pg_ctl -D $cluster -o '-p 55468 -h 127.0.0.1 -c shared_buffers=32MB' -l $log -w start
    if ($LASTEXITCODE) { throw "Could not start the development database. Check $log." }
    $started = $true
    $env:DATABASE_URL = "postgres://poketto_dev:$password@127.0.0.1:55468/postgres?sslmode=disable"
    $env:POKETTO_DATA_DIR = Join-Path $dev 'files'
    $env:POKETTO_ADDR = '127.0.0.1:8787'
    & $exe
    if ($LASTEXITCODE) { throw 'Poketto exited with an error.' }
} finally {
    $env:DATABASE_URL, $env:POKETTO_DATA_DIR, $env:POKETTO_ADDR = $previous
    Pop-Location
    if ($started) {
        pg_ctl -D $cluster -m fast -w stop
        if ($LASTEXITCODE) { Write-Warning "Check the development database at $cluster." }
    }
}
