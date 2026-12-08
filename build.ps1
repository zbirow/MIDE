<#
.SYNOPSIS
  Buduje MIDE.exe (DLL menu Windows 11, ikona, manifest) – opcjonalnie z podpisem cyfrowym.

.DESCRIPTION
  Bez podpisu:   .\build.ps1
  Z podpisem – wybierz JEDEN sposób (szczegóły w PODPISYWANIE.md):
    .\build.ps1 -SelfSigned                              certyfikat samopodpisany (darmowy)
    .\build.ps1 -CertThumbprint <odcisk>                 certyfikat z magazynu Windows (kupiony, token USB)
    .\build.ps1 -PfxPath cert.pfx                        certyfikat z pliku .pfx (zapyta o hasło)
    .\build.ps1 -AzureMetadata m.json -AzureDlib <dll> -Publisher "CN=…"   Azure Trusted Signing
  Dodatkowo:
    -Version 1.2.0   wersja programu i pakietu (zwiększaj przy każdym wydaniu)
    -Install         po zbudowaniu zainstaluj na tym komputerze
    -TrustCert       (z -Install) zaufaj certyfikatowi samopodpisanemu na tym komputerze (okno UAC)
    -NoTimestamp     podpis bez znacznika czasu (np. bez internetu)
#>
[CmdletBinding(DefaultParameterSetName = 'None')]
param(
    [switch]$Install,
    [switch]$TrustCert,
    [ValidatePattern('^\d+\.\d+\.\d+$')][string]$Version = '1.0.0',

    [Parameter(ParameterSetName = 'Self', Mandatory)][switch]$SelfSigned,
    [Parameter(ParameterSetName = 'Store', Mandatory)][string]$CertThumbprint,
    [Parameter(ParameterSetName = 'Pfx', Mandatory)][string]$PfxPath,
    [Parameter(ParameterSetName = 'Pfx')][SecureString]$PfxPassword,
    [Parameter(ParameterSetName = 'Azure', Mandatory)][string]$AzureMetadata,
    [Parameter(ParameterSetName = 'Azure', Mandatory)][string]$AzureDlib,

    # Wystawca: dla -SelfSigned nazwa nowego certyfikatu (domyślnie CN=MIDE),
    # dla Azure dokładny Subject certyfikatu z profilu. W pozostałych przypadkach brany z certyfikatu.
    [string]$Publisher,
    [string]$TimestampUrl,
    [switch]$NoTimestamp
)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$mode = $PSCmdlet.ParameterSetName
$sign = $mode -ne 'None'

function Find-SdkTool([string]$name) {
    $kits = "${env:ProgramFiles(x86)}\Windows Kits\10\bin"
    $tool = Get-ChildItem $kits -Directory -ErrorAction SilentlyContinue |
        Where-Object Name -Match '^10\.' | Sort-Object { [version]$_.Name } -Descending |
        ForEach-Object { Join-Path $_.FullName "x64\$name" } | Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $tool) { throw "Nie znaleziono $name – zainstaluj Windows SDK (Visual Studio Installer → Windows SDK)." }
    $tool
}
function Write-Utf8([string]$path, [string]$text) {
    [IO.File]::WriteAllText((Join-Path $PSScriptRoot $path), $text, (New-Object Text.UTF8Encoding $false))
}

# ---------------------------------------------------------------- certyfikat
$cert = $null
$signArgs = @()
if ($sign) {
    $signtool = Find-SdkTool 'signtool.exe'
    switch ($mode) {
        'Self' {
            if (-not $Publisher) { $Publisher = 'CN=MIDE' }
            $cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert |
                Where-Object { $_.Subject -eq $Publisher -and $_.Issuer -eq $Publisher -and $_.HasPrivateKey -and $_.NotAfter -gt (Get-Date).AddDays(30) } |
                Sort-Object NotAfter -Descending | Select-Object -First 1
            if (-not $cert) {
                $cert = New-SelfSignedCertificate -Type CodeSigningCert -Subject $Publisher `
                    -CertStoreLocation Cert:\CurrentUser\My -KeyExportPolicy Exportable `
                    -KeyAlgorithm RSA -KeyLength 3072 -HashAlgorithm SHA256 `
                    -NotAfter (Get-Date).AddYears(5) -FriendlyName 'MIDE – podpisywanie kodu'
                Write-Host "Utworzono certyfikat samopodpisany $Publisher (odcisk $($cert.Thumbprint))" -ForegroundColor Yellow
                Write-Host "w Cert:\CurrentUser\My. Zrób kopię zapasową z kluczem prywatnym – patrz PODPISYWANIE.md." -ForegroundColor Yellow
            }
            $signArgs = @('/sha1', $cert.Thumbprint, '/s', 'My')
        }
        'Store' {
            $tp = ($CertThumbprint -replace '[^0-9A-Fa-f]', '').ToUpper()
            $cert = Get-ChildItem Cert:\CurrentUser\My, Cert:\LocalMachine\My | Where-Object Thumbprint -EQ $tp | Select-Object -First 1
            if (-not $cert) { throw "Nie ma certyfikatu o odcisku $tp w Cert:\CurrentUser\My ani Cert:\LocalMachine\My." }
            $signArgs = @('/sha1', $cert.Thumbprint)
            if ($cert.PSParentPath -like '*LocalMachine*') { $signArgs += '/sm' }
        }
        'Pfx' {
            $pfx = (Resolve-Path $PfxPath).Path
            if (-not $PfxPassword) { $PfxPassword = Read-Host "Hasło do $pfx" -AsSecureString }
            $plain = [Runtime.InteropServices.Marshal]::PtrToStringUni(
                [Runtime.InteropServices.Marshal]::SecureStringToGlobalAllocUnicode($PfxPassword))
            $cert = New-Object Security.Cryptography.X509Certificates.X509Certificate2($pfx, $plain)
            $signArgs = @('/f', $pfx, '/p', $plain)
        }
        'Azure' {
            if (-not $Publisher) { throw 'Dla Azure Trusted Signing podaj -Publisher: dokładny Subject certyfikatu z profilu (np. "CN=Jan Kowalski, O=Jan Kowalski, L=Kraków, C=PL").' }
            $signArgs = @('/dlib', (Resolve-Path $AzureDlib).Path, '/dmdf', (Resolve-Path $AzureMetadata).Path)
            if (-not $TimestampUrl) { $TimestampUrl = 'http://timestamp.acs.microsoft.com' }
        }
    }
    if ($cert) {
        $Publisher = $cert.Subject
        $eku = $cert.EnhancedKeyUsageList.ObjectId
        if ($eku -and $eku -notcontains '1.3.6.1.5.5.7.3.3') { throw "Certyfikat $Publisher nie jest przeznaczony do podpisywania kodu (brak EKU Code Signing)." }
    }
    if (-not $TimestampUrl) { $TimestampUrl = 'http://timestamp.digicert.com' }
}
function Invoke-Sign([string[]]$files) {
    $a = @('sign', '/fd', 'SHA256', '/q') + $signArgs
    if (-not $NoTimestamp) { $a += @('/tr', $TimestampUrl, '/td', 'SHA256') }
    & $signtool @a @files
    if ($LASTEXITCODE -ne 0) { throw "Podpisywanie nie powiodło się: $($files -join ', ')" }
}
if (-not $Publisher) { $Publisher = 'CN=MIDE' }
$pkgVersion = "$Version.0"

# ---------------------------------------------------------------- 1. ikony
go run ./tools/genicon .
if ($LASTEXITCODE -ne 0) { throw 'Generowanie ikon nie powiodło się.' }

# ---------------------------------------------------------------- 2. DLL rozszerzenia powłoki (MSVC)
$vswhere = "${env:ProgramFiles(x86)}\Microsoft Visual Studio\Installer\vswhere.exe"
$vs = & $vswhere -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath
if (-not $vs) { throw 'Nie znaleziono Visual Studio z narzędziami C++ (MSVC).' }
$vcvars = Join-Path $vs 'VC\Auxiliary\Build\vcvars64.bat'
New-Item -ItemType Directory -Force shellext\bin, shellext\obj | Out-Null
$cl = 'cl /nologo /O2 /EHsc /MT /LD /W4 /std:c++17 /utf-8 /DUNICODE /D_UNICODE ' +
      '/Foshellext\obj\ shellext\MIDEShell.cpp ' +
      '/link /DEF:shellext\MIDEShell.def /OUT:shellext\bin\MIDEShell.dll /IMPLIB:shellext\obj\MIDEShell.lib'
cmd /c "`"$vcvars`" >nul 2>nul && $cl"
if ($LASTEXITCODE -ne 0) { throw 'Kompilacja DLL nie powiodła się.' }

# ---------------------------------------------------------------- 3. pliki pakietu (shellext\out → wbudowane w exe)
$out = 'shellext\out'
Remove-Item $out, shellext\pkg -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force "$out\Assets", 'shellext\pkg\Assets' | Out-Null
Copy-Item shellext\bin\MIDEShell.dll $out
Copy-Item shellext\Assets\*.png "$out\Assets"
Copy-Item shellext\Assets\*.png 'shellext\pkg\Assets'
$manifest = Get-Content shellext\AppxManifest.xml -Raw -Encoding UTF8
$manifest = $manifest -replace '(<Identity [^>]*\bPublisher=")[^"]*"', ('${1}' + [Security.SecurityElement]::Escape($Publisher) + '"')
$manifest = $manifest -replace '(<Identity [^>]*\bVersion=")[^"]*"', ('${1}' + $pkgVersion + '"')
Write-Utf8 "$out\AppxManifest.xml" $manifest
Write-Utf8 'shellext\pkg\AppxManifest.xml' $manifest

if ($sign) {
    Invoke-Sign "$out\MIDEShell.dll"
    $makeappx = Find-SdkTool 'makeappx.exe'
    & $makeappx pack /d shellext\pkg /p "$out\MIDE.msix" /nv /o | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'makeappx nie powiódł się.' }
    Invoke-Sign "$out\MIDE.msix"
    $isSelfSigned = [bool]($cert -and $cert.Subject -eq $cert.Issuer)
    if ($cert) { [IO.File]::WriteAllBytes((Join-Path $PSScriptRoot "$out\MIDE.cer"), $cert.Export('Cert')) }
    $info = [ordered]@{ publisher = $Publisher; thumbprint = $(if ($cert) { $cert.Thumbprint } else { '' }); selfSigned = $isSelfSigned }
    Write-Utf8 "$out\signing.json" ($info | ConvertTo-Json)
}

# ---------------------------------------------------------------- 4. zasoby exe (ikona, manifest DPI, wersja)
$winres = Join-Path (go env GOPATH) 'bin\go-winres.exe'
if (-not (Test-Path $winres)) { go install github.com/tc-hib/go-winres@latest }
& $winres make --in winres\winres.json --out rsrc --product-version $pkgVersion --file-version $pkgVersion
if ($LASTEXITCODE -ne 0) { throw 'go-winres nie powiódł się.' }

# ---------------------------------------------------------------- 5. program
New-Item -ItemType Directory -Force dist | Out-Null
go build -trimpath -ldflags "-s -w -H windowsgui -X main.appVersion=$Version" -o dist\MIDE.exe .
if ($LASTEXITCODE -ne 0) { throw 'go build nie powiódł się.' }
if ($sign) { Invoke-Sign dist\MIDE.exe }

Write-Host ''
Write-Host "Zbudowano: $PSScriptRoot\dist\MIDE.exe (wersja $Version)" -ForegroundColor Green
if ($sign) {
    $kind = if ($isSelfSigned) { 'samopodpisany – u innych instalator poprosi raz o uprawnienia administratora' } else { 'certyfikat zaufanego wystawcy' }
    Write-Host "Podpisano: $Publisher ($kind)" -ForegroundColor Green
} else {
    Write-Host 'Bez podpisu – u innych nowe menu Windows 11 zadziała tylko w trybie dewelopera.' -ForegroundColor DarkYellow
}

if ($Install) {
    $log = Join-Path $env:TEMP 'mide-install.txt'
    $installArgs = @('--install', '--quiet')
    if (-not $TrustCert) { $installArgs += '--no-trust' }
    Start-Process -FilePath dist\MIDE.exe -ArgumentList $installArgs -RedirectStandardOutput $log -Wait -WindowStyle Hidden
    Get-Content $log -Encoding UTF8
}
