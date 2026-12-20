# Installs the latest tql on Windows, into %LOCALAPPDATA%\Programs\tql, and puts
# that folder on your PATH. No administrator rights needed. In PowerShell:
#
#   irm https://raw.githubusercontent.com/yuuzanameu/tql/main/install.ps1 | iex
#
# $env:TQL_VERSION (v0.1.1) chooses another release. Running it again updates.
# It works in the PowerShell that comes with Windows 10 and 11. Keep it ASCII.

# A block of its own, so that nothing here stays behind in your session. Errors
# are thrown: "exit" would close your window.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # the progress bar slows downloads badly
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $repo = 'yuuzanameu/tql'
    $dir = Join-Path $env:LOCALAPPDATA 'Programs\tql'

    # A 32-bit PowerShell reports the real processor in the second variable.
    $cpu = $env:PROCESSOR_ARCHITEW6432
    if (-not $cpu) { $cpu = $env:PROCESSOR_ARCHITECTURE }
    switch ($cpu) {
        'AMD64' { $arch = 'amd64' }
        'ARM64' { $arch = 'arm64' }
        default { throw "tql install: there is no release for $cpu" }
    }

    $tag = $env:TQL_VERSION
    if (-not $tag) { $tag = (Invoke-RestMethod "https://api.github.com/repos/$repo/releases/latest").tag_name }
    $file = "tql_$($tag.TrimStart('v'))_windows_$arch.zip"
    $from = "https://github.com/$repo/releases/download/$tag"

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid())
    New-Item -ItemType Directory $tmp | Out-Null
    try {
        Write-Host "downloading tql $tag for windows/$arch"
        Invoke-WebRequest -UseBasicParsing "$from/$file" -OutFile "$tmp\$file"
        Invoke-WebRequest -UseBasicParsing "$from/checksums.txt" -OutFile "$tmp\checksums.txt"
        $line = Get-Content "$tmp\checksums.txt" | Where-Object { ($_ -split '\s+')[1] -eq $file }
        if (-not $line -or ($line -split '\s+')[0] -ne (Get-FileHash "$tmp\$file" -Algorithm SHA256).Hash) {
            throw 'tql install: the download does not match its checksum'
        }
        Expand-Archive "$tmp\$file" "$tmp\out"
        New-Item -ItemType Directory -Force $dir | Out-Null
        try { Copy-Item "$tmp\out\tql.exe" "$dir\tql.exe" -Force }
        catch { throw "tql install: cannot replace $dir\tql.exe (close tql if it is running): $_" }
    }
    finally { Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue }

    # Add the folder to the user's PATH, leaving %VARIABLES% in it as written.
    $key = Get-Item 'HKCU:\Environment'
    $path = $key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
    if (($path -split ';') -notcontains $dir) {
        $new = (@($path.TrimEnd(';'), $dir) | Where-Object { $_ }) -join ';'
        Set-ItemProperty 'HKCU:\Environment' Path $new -Type ExpandString
        # Setting any variable this way tells Windows to read them all again.
        [Environment]::SetEnvironmentVariable('TQL_INSTALL', '1', 'User')
        [Environment]::SetEnvironmentVariable('TQL_INSTALL', $null, 'User')
    }
    if (($env:Path -split ';') -notcontains $dir) { $env:Path = "$env:Path;$dir" }

    Write-Host "installed $(& "$dir\tql.exe" -version) in $dir"
    Write-Host 'run it with: tql'
}
