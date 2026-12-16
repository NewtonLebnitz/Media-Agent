$ErrorActionPreference = 'Stop'
$runtime = Join-Path $PSScriptRoot '.runtime'
$prefix = Join-Path $runtime 'envs/media'
$python = Join-Path $prefix 'python.exe'
if (-not (Test-Path -LiteralPath $python -PathType Leaf)) {
    throw "Project Conda environment missing. Run .\setup.ps1 from $PSScriptRoot"
}
$localEnv = @{
    PATH = "$prefix;$prefix\Library\bin;$prefix\Scripts;$env:PATH"
    PYTHONNOUSERSITE = '1'
    PYTHONUTF8 = '1'
    OMP_NUM_THREADS = '1'
    OPENBLAS_NUM_THREADS = '1'
    OPENCV_FOR_THREADS_NUM = '1'
    OPENCV_FFMPEG_THREADS = '2'
    MAGICK_THREAD_LIMIT = '1'
    GEGL_THREADS = '1'
    TEMP = "$runtime\tmp"
    TMP = "$runtime\tmp"
    HF_HOME = "$runtime\cache\huggingface"
    HF_HUB_OFFLINE = '1'
    MAGICK_TEMPORARY_PATH = "$runtime\tmp"
    XDG_CACHE_HOME = "$runtime\cache"
    XDG_CONFIG_HOME = "$runtime\config"
}
$saved = @{}
try {
    foreach ($name in $localEnv.Keys) {
        $saved[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
        [Environment]::SetEnvironmentVariable($name, $localEnv[$name], 'Process')
    }
    if ($MyInvocation.ExpectingInput -and ($args -contains 'consult' -or ($args -contains 'library' -and $args -contains 'review'))) {
        $OutputEncoding = [Text.UTF8Encoding]::new($false)
        $input | & $python -B "$PSScriptRoot\media_agent\cli.py" @args
    } else {
        & $python -B "$PSScriptRoot\media_agent\cli.py" @args
    }
    $result = $LASTEXITCODE
} finally {
    foreach ($name in $saved.Keys) {
        [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process')
    }
}
exit $result
