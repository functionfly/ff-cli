# FunctionFly CLI installer for Windows
# Usage: iwr -useb https://raw.githubusercontent.com/functionfly/ff-cli/main/scripts/install.ps1 | iex

$ErrorActionPreference = "Stop"

$Repo = "functionfly/ff-cli"
$Binary = "ff"
$InstallDir = if ($env:FF_INSTALL_DIR) { $env:FF_INSTALL_DIR } else { "$env:LOCALAPPDATA\ff\bin" }

# Pinned cosign release used when the installer has to bootstrap cosign.
# The SHA-256 is from the official cosign v2.4.1 checksums; pinning it keeps
# the verification chain anchored to this script instead of trusting a
# download fetched from the same release.
$CosignVersion = "v2.4.1"
$CosignWindowsAmd64Sha256 = "8d57f8a42a981d27290c4227271fa9f0f62ca6630eb4a21d316bd6b01405b87c"

function Write-Info { param([string]$Msg) Write-Host "[ff] $Msg" -ForegroundColor Blue }
function Write-Ok   { param([string]$Msg) Write-Host "[ff] $Msg" -ForegroundColor Green }
function Write-Die  { param([string]$Msg) Write-Host "[ff] error: $Msg" -ForegroundColor Red; exit 1 }

function Get-LatestVersion {
    $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ "Accept" = "application/vnd.github+json" }
    return $release.tag_name
}

function Main {
    $arch = if ([Environment]::Is64BitOperatingSystem) {
        if ((Get-CimInstance Win32_OperatingSystem).SystemArchitecture -match "ARM") { "arm64" } else { "amd64" }
    } else {
        Write-Die "32-bit Windows is not supported"
    }

    $version = if ($env:FF_VERSION) { $env:FF_VERSION } else { Get-LatestVersion }
    $versionNum = $version -replace "^v", ""

    Write-Info "Installing ff $version for windows/$arch..."

    $archive = "${Binary}_${versionNum}_windows_${arch}.zip"
    $url = "https://github.com/$Repo/releases/download/$version/$archive"

    $tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ([System.Guid]::NewGuid().ToString())
    New-Item -ItemType Directory -Path $tmpDir | Out-Null

    try {
        Write-Info "Downloading $url"
        $archivePath = Join-Path $tmpDir $archive
        Invoke-WebRequest -Uri $url -OutFile $archivePath -UseBasicParsing

        # VERIFICATION IS MANDATORY, NOT BEST-EFFORT.
        #
        # The previous version verified the checksum only if the checksums
        # file downloaded AND listed this archive; every other path fell
        # through to the install. "Tampered release", "release server
        # unreachable" and "archive renamed" were therefore indistinguishable
        # from success, and all three ended with the binary copied onto the
        # user's PATH.
        #
        # The rules now: checksums.txt must download, must list this
        # archive, the digest must match, and the checksums file must carry
        # a cosign signature that verifies. Any failure exits non-zero.
        $checksumsUrl = "https://github.com/$Repo/releases/download/$version/checksums.txt"
        $checksumsPath = Join-Path $tmpDir "checksums.txt"
        $signaturePath = "$checksumsPath.sig"
        $certPath = "$checksumsPath.pem"

        try {
            Invoke-WebRequest -Uri $checksumsUrl -OutFile $checksumsPath -UseBasicParsing
        } catch {
            Write-Die "Could not download checksums.txt - refusing to install an unverified binary."
        }

        $expectedHash = (Get-Content $checksumsPath | Where-Object { $_ -match [regex]::Escape($archive) } | ForEach-Object { ($_ -split '\s+')[0] } | Select-Object -First 1)
        if (-not $expectedHash) {
            Write-Die "checksums.txt does not list $archive - refusing to install an unverified binary."
        }

        $actualHash = (Get-FileHash -Path $archivePath -Algorithm SHA256).Hash.ToLower()
        if ($actualHash -ne $expectedHash.ToLower()) {
            Write-Die "Checksum verification failed. Expected $expectedHash, got $actualHash"
        }
        Write-Info "Checksum verified"

        # Verify the cosign signature over checksums.txt.
        #
        # An unsigned checksums file only proves the download did not
        # corrupt; anyone able to write a release asset could write a
        # matching one. The signature binds the checksum list to a keyless
        # OIDC identity issued to THIS repository's release workflow.
        #
        # cosign is not a prerequisite: if it is not on PATH, download the
        # pinned cosign build into the private temp directory and verify its
        # pinned SHA-256 before running it.
        $cosign = Get-Command cosign -ErrorAction SilentlyContinue
        if ($cosign) {
            $cosignPath = $cosign.Source
        } else {
            if ($arch -ne "amd64") {
                Write-Die "cosign not found and no pinned cosign build is available for windows/$arch - install it from https://github.com/sigstore/cosign/releases and re-run."
            }
            $cosignPath = Join-Path $tmpDir "cosign.exe"
            Write-Info "cosign not found; downloading pinned cosign $CosignVersion..."
            $cosignUrl = "https://github.com/sigstore/cosign/releases/download/$CosignVersion/cosign-windows-amd64.exe"
            try {
                Invoke-WebRequest -Uri $cosignUrl -OutFile $cosignPath -UseBasicParsing
            } catch {
                Write-Die "Could not download pinned cosign - cannot verify the release signature, refusing to install."
            }
            $cosignHash = (Get-FileHash -Path $cosignPath -Algorithm SHA256).Hash.ToLower()
            if ($cosignHash -ne $CosignWindowsAmd64Sha256) {
                Write-Die "Pinned cosign checksum verification failed - refusing to install."
            }
        }

        try {
            Invoke-WebRequest -Uri "$checksumsUrl.sig" -OutFile $signaturePath -UseBasicParsing
            Invoke-WebRequest -Uri "$checksumsUrl.pem" -OutFile $certPath -UseBasicParsing
        } catch {
            Write-Die "Could not download the release signature - refusing to install an unverified binary."
        }

        # --certificate-identity is an exact match, so match the release tag
        # with --certificate-identity-regexp instead. The pattern is pinned
        # to this repository's release workflow; there is deliberately no
        # environment override that could widen the accepted identity.
        $identityRegexp = "^https://github[.]com/functionfly/ff-cli/[.]github/workflows/release[.]yml@refs/tags/v[0-9].*$"

        & $cosignPath verify-blob `
            --certificate $certPath `
            --signature $signaturePath `
            --certificate-identity-regexp $identityRegexp `
            --certificate-oidc-issuer "https://token.actions.githubusercontent.com" `
            $checksumsPath | Out-Null
        if ($LASTEXITCODE -ne 0) {
            Write-Die "Release signature verification FAILED - refusing to install."
        }
        Write-Info "Release signature verified"

        Write-Info "Extracting..."
        Expand-Archive -Path $archivePath -DestinationPath $tmpDir -Force

        $binaryPath = Get-ChildItem -Path $tmpDir -Name $Binary -Recurse -File | Select-Object -First 1
        if (-not $binaryPath) {
            Write-Die "Binary not found in archive"
        }
        $binaryPath = Join-Path $tmpDir $binaryPath

        if (-not (Test-Path $InstallDir)) {
            New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
        }

        $destPath = Join-Path $InstallDir "${Binary}.exe"
        Copy-Item -Path $binaryPath -Destination $destPath -Force

        # Add to PATH if not already there
        $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
        if ($userPath -notlike "*$InstallDir*") {
            Write-Info "Adding $InstallDir to your PATH"
            [Environment]::SetEnvironmentVariable("Path", "$userPath;$InstallDir", "User")
            $env:Path = "$env:Path;$InstallDir"
        }

        Write-Ok "ff $version installed to $destPath"
        Write-Ok "Run 'ff --help' to get started."
    }
    finally {
        Remove-Item -Path $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}

Main
