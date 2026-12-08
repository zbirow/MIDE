# Signing MIDE

The “Open in MIDE” entry in the **new** Windows 11 context menu comes from an MSIX package. Windows installs
such a package only if it is signed with a certificate it trusts; without a signature it can be registered
only in **Developer Mode**. This document explains how to sign MIDE so the entry works on other computers
without Developer Mode. ([Polska wersja](PODPISYWANIE.md))

## What the person you give `MIDE.exe` to will see

| How it was built | New Windows 11 menu on their computer |
|---|---|
| `.\build.ps1` (unsigned) | only with Developer Mode on; otherwise the entry is under “Show more options” |
| `.\build.ps1 -SelfSigned` (own certificate, free) | works after **one** UAC prompt during installation (consent to trust the certificate) |
| purchased certificate or Azure Trusted Signing | works right away, no UAC and no Developer Mode |

In every case the entry for **drives** (C:\\, D:\\…) is under “Show more options”, because the new menu
doesn't support drives.

Signing doesn't affect starting the program itself: an `MIDE.exe` downloaded from the internet that is
self-signed or unsigned still shows a SmartScreen warning (“Windows protected your PC” → **More info** →
**Run anyway**). Only a certificate from a trusted issuer builds SmartScreen reputation over time.

## What to distribute

Only **`dist\MIDE.exe`**: the menu DLL, the manifest, the signed `MIDE.msix` package and the `MIDE.cer`
certificate are embedded in it. The recipient starts the program and clicks ⚙ → **Trust and install**
(or **Install and add to menu**), or runs:

```powershell
.\MIDE.exe --install
```

With a self-signed certificate `--install` asks for administrator consent right away; `--no-trust` skips
that (the entry then stays under “Show more options” unless Developer Mode is on). Uninstalling
(⚙ → **Uninstall**, *Settings → Apps* or `MIDE.exe --uninstall`) also removes the certificate from the
trusted store – again one UAC prompt.

---

## Option 1: own (self-signed) certificate – free

```powershell
.\build.ps1 -SelfSigned -Version 1.0.0
```

- On first use the script creates a code signing certificate **CN=MIDE** in `Cert:\CurrentUser\My`
  (valid for 5 years, RSA 3072). Later builds reuse it. Use `-Publisher "CN=Your name"` for a different name.
- Signed files: `MIDEShell.dll`, `MIDE.msix` and `MIDE.exe` (SHA-256, timestamped).
- To install on your own computer and trust the certificate right away:

  ```powershell
  .\build.ps1 -SelfSigned -Install -TrustCert
  ```

### What “trust the certificate” means

MIDE adds `MIDE.cer` (the certificate only, without the private key) to the **Trusted People** store
(`LocalMachine\TrustedPeople`) – the same as `certutil -addstore TrustedPeople MIDE.cer`. That store is not a
certificate authority and can't issue other certificates, but the computer will trust **all** packages and
programs signed with this key. That's why the private key must stay with you only.

### Back up the key – do it now

If you lose the key (Windows reinstall, new computer), a new certificate will have a different thumbprint
and every user will have to trust it again. Export with the private key:

```powershell
$c = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert | Where-Object Subject -EQ 'CN=MIDE' | Sort-Object NotAfter -Descending | Select-Object -First 1
Export-PfxCertificate -Cert $c -FilePath 'D:\Safe\MIDE-signing.pfx' -Password (Read-Host 'Password for the .pfx file' -AsSecureString)
```

Keep the `.pfx` file **outside the project folder** (never commit it or send it to anyone), e.g. on an
encrypted drive or in a password manager.

On another build computer:

```powershell
Import-PfxCertificate -FilePath 'D:\Safe\MIDE-signing.pfx' -CertStoreLocation Cert:\CurrentUser\My -Password (Read-Host 'Password' -AsSecureString)
.\build.ps1 -SelfSigned
```

or without importing: `.\build.ps1 -PfxPath 'D:\Safe\MIDE-signing.pfx'` (asks for the password).

---

## Option 2: purchased code signing certificate (OV)

Issuers include Certum (which also has a cheaper offer for open-source developers), Sectigo, DigiCert and
SSL.com. Since June 2023 the private key of such a certificate must live on a hardware USB token, a smart
card or a cloud HSM, so you won't get a plain `.pfx` file. After installing the token driver (or a cloud
app such as Certum SimplySign Desktop) the certificate shows up in the Windows store:

```powershell
Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert | Format-List Subject, Thumbprint, NotAfter
```

Build with the `Thumbprint` from that list:

```powershell
.\build.ps1 -CertThumbprint 0123456789ABCDEF0123456789ABCDEF01234567 -Version 1.0.0
```

The publisher name in the package is taken from the certificate automatically. The token may ask for a PIN
for each of the three signatures (DLL, MSIX, EXE).

---

## Option 3: Azure Trusted Signing

A Microsoft service with a monthly subscription. Its certificates are trusted by Windows and Azure manages
the key. Availability for individuals depends on the country – check the documentation before creating an
account. Microsoft may also rename the service.

1. In the Azure portal: Trusted Signing account → identity validation → **Public Trust** certificate profile.
2. Install the .NET 8 Runtime and the `Microsoft.Trusted.Signing.Client` NuGet package.
   You need `bin\x64\Azure.CodeSigning.Dlib.dll` from that package.
3. Create `metadata.json` (the region endpoint is shown in the portal):

   ```json
   {
     "Endpoint": "https://weu.codesigning.azure.net",
     "CodeSigningAccountName": "account-name",
     "CertificateProfileName": "profile-name"
   }
   ```

4. Sign in (`az login`) and build:

   ```powershell
   .\build.ps1 -AzureMetadata .\metadata.json -AzureDlib 'C:\…\bin\x64\Azure.CodeSigning.Dlib.dll' -Publisher 'CN=Jane Doe, O=Jane Doe, L=Seattle, S=Washington, C=US' -Version 1.0.0
   ```

`-Publisher` must be **exactly** equal to the *Subject* of the profile's certificate (including order and
spaces). If it doesn't match, the build stops while signing `MIDE.msix` – by then the DLL is already signed
and you can read the correct value from it:

```powershell
(Get-AuthenticodeSignature shellext\out\MIDEShell.dll).SignerCertificate.Subject
```

---

## Versions

`-Version 1.2.0` sets the program version (shown in *Settings → Apps* and in the ⚙ dialog) and the package
version (`1.2.0.0`). Increase it for every release you give to others.

## Checking the signature

```powershell
Get-AuthenticodeSignature dist\MIDE.exe | Format-List Status, StatusMessage, SignerCertificate
```

With a self-signed certificate `Status` is `UnknownError` (“…root certificate which is not trusted”) –
that's expected: Windows doesn't trust it as a certificate authority, and *Trusted People* is enough to
install the package. With a purchased or Azure certificate it should be `Valid`.

## Revoking trust and removing the certificate

- On users' computers: uninstalling MIDE removes the certificate from the trusted store. Manually
  (administrator console): `certutil -delstore TrustedPeople <thumbprint>`.
- On the build computer: `Remove-Item Cert:\CurrentUser\My\<thumbprint>` (back it up first).

## Troubleshooting

| Message | Cause and fix |
|---|---|
| `0x800B0109` when installing the package | Windows doesn't trust the certificate – click **Trust and install**, or run `--install` without `--no-trust` |
| `publisher name … must match the subject` (signtool) | `-Publisher` differs from the certificate subject (see Azure above) |
| timestamp server error | no internet – use `-TimestampUrl <another server>` or `-NoTimestamp` (a signature without a timestamp stops being valid when the certificate expires) |
| `signtool.exe / makeappx.exe not found` | install the Windows SDK (Visual Studio Installer → Individual components → Windows SDK) |
