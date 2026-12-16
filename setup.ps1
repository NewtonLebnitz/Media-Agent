param(
    [switch]$ImageMagick,
    [switch]$PortableGimp
)

$ErrorActionPreference = 'Stop'
$runtime = Join-Path $PSScriptRoot '.runtime'
$prefix = Join-Path $runtime 'envs/media'
New-Item -ItemType Directory -Force -Path "$runtime/tmp","$runtime/pkgs","$runtime/envs","$runtime/cache" | Out-Null
if (-not (Get-Command conda -ErrorAction SilentlyContinue)) {
    throw 'An existing Anaconda installation is required. Run from Anaconda PowerShell Prompt.'
}

$localEnv = @{
    CONDA_PKGS_DIRS = "$runtime\pkgs"
    CONDA_ENVS_PATH = "$runtime\envs"
    CONDA_REGISTER_ENVS = 'false'
    CONDA_NUMBER_CHANNEL_NOTICES = '0'
    TEMP = "$runtime\tmp"
    TMP = "$runtime\tmp"
    PIP_CACHE_DIR = "$runtime\cache\pip"
    PIP_CONFIG_FILE = 'NUL'
    PIP_DISABLE_PIP_VERSION_CHECK = '1'
    PYTHONNOUSERSITE = '1'
    XDG_CACHE_HOME = "$runtime\cache"
    XDG_CONFIG_HOME = "$runtime\config"
}
$saved = @{}
try {
    foreach ($name in $localEnv.Keys) {
        $saved[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
        [Environment]::SetEnvironmentVariable($name, $localEnv[$name], 'Process')
    }
    $condaArgs = @('--yes', '--prefix', $prefix, '--override-channels', '-c', 'conda-forge')
    $magickExe = Join-Path $prefix 'Library/bin/magick.exe'
    $sevenZip = Join-Path $prefix 'bin/7z.exe'
    $optional = @()
    if ($ImageMagick -and -not (Test-Path -LiteralPath $magickExe)) { $optional += 'imagemagick' }
    if ($PortableGimp -and -not (Test-Path -LiteralPath $sevenZip)) { $optional += '7zip' }
    if (-not (Test-Path -LiteralPath "$prefix/python.exe")) {
        $packages = @('python=3.12', 'pip', 'ffmpeg>=7.1', 'pillow') + $optional
        & conda create @condaArgs @packages
        if ($LASTEXITCODE -ne 0) { throw "Conda create failed ($LASTEXITCODE)." }
    } elseif ($optional.Count) {
        & conda install @condaArgs --freeze-installed @optional
        if ($LASTEXITCODE -ne 0) { throw "Optional tool setup failed ($LASTEXITCODE)." }
    }
    $saved['PATH'] = $env:PATH
    $env:PATH = "$prefix;$prefix\Library\bin;$prefix\Scripts;$env:PATH"
    & "$prefix/python.exe" -B -m pip --isolated --cache-dir "$runtime/cache/pip" --disable-pip-version-check install --only-binary=:all: -r "$PSScriptRoot/requirements.txt"
    if ($LASTEXITCODE -ne 0) { throw "Python package setup failed ($LASTEXITCODE)." }

    if ($PortableGimp) {
        $tools = (New-Item -ItemType Directory -Force -Path "$runtime/tools").FullName
        $archive = Join-Path $tools 'GIMPPortable_3.2.6_Rev_3.paf.exe'
        $gimp = Join-Path $tools 'gimp-portable'
        $checksum = '5AA0B01C0C6CA10EE2BEFA33B6D5FB68A0850EE452D8A21D077B1C4DA418380C'
        if (-not (Get-ChildItem -LiteralPath $gimp -Filter 'gimp-console-*.exe' -File -Recurse -ErrorAction SilentlyContinue)) {
            if (-not (Test-Path -LiteralPath $archive -PathType Leaf)) {
                $url = 'https://portableapps.com/redir2/?a=GIMPPortable&s=s&d=pa&f=GIMPPortable_3.2.6_Rev_3.paf.exe'
                & curl.exe -fLsS --retry 2 --connect-timeout 30 --max-time 600 $url -o "$archive.download"
                if ($LASTEXITCODE -ne 0) { throw 'GIMP portable archive download failed.' }
                if ((Get-FileHash -LiteralPath "$archive.download").Hash -ne $checksum) {
                    throw 'GIMP portable archive failed checksum verification.'
                }
                Move-Item -LiteralPath "$archive.download" -Destination $archive
            }
            if ((Get-FileHash -LiteralPath $archive).Hash -ne $checksum) {
                throw "GIMP portable archive hash differs from its published checksum: $archive"
            }
            & $sevenZip x '-y' "-o$gimp" $archive 'App\*'
            if ($LASTEXITCODE -ne 0) { throw "GIMP portable extraction failed ($LASTEXITCODE)." }
        }
    }
} finally {
    foreach ($name in $saved.Keys) {
        [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process')
    }
}
