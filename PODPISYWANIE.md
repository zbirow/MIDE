# Podpisywanie MIDE

Wpis „Otwórz w MIDE” w **nowym** menu kontekstowym Windows 11 pochodzi z pakietu MSIX. Windows instaluje
taki pakiet tylko wtedy, gdy jest podpisany certyfikatem, któremu ufa. Bez podpisu da się go
zarejestrować jedynie w **Trybie dewelopera**. Ten plik opisuje, jak podpisać MIDE, żeby wpis działał
u innych bez trybu dewelopera. ([English version](SIGNING.md))

## Co zobaczy osoba, której dasz `MIDE.exe`

| Jak zbudowano | Nowe menu Windows 11 u tej osoby |
|---|---|
| `.\build.ps1` (bez podpisu) | tylko z włączonym Trybem dewelopera; bez niego wpis jest w „Pokaż więcej opcji” |
| `.\build.ps1 -SelfSigned` (certyfikat własny, darmowy) | działa po **jednym** oknie UAC przy instalacji (zgoda na zaufanie certyfikatowi) |
| certyfikat kupiony albo Azure Trusted Signing | działa od razu, bez UAC i bez trybu dewelopera |

We wszystkich przypadkach wpis dla **dysków** (C:\\, D:\\…) jest w „Pokaż więcej opcji”, bo nowe menu
nie obsługuje dysków.

Podpis nie dotyczy samego uruchamiania programu: pobrany z internetu `MIDE.exe` z certyfikatem
własnym albo bez podpisu i tak pokaże ostrzeżenie SmartScreen („Windows ochronił ten komputer” →
**Więcej informacji** → **Uruchom mimo to**). Reputację w SmartScreen buduje z czasem tylko
certyfikat zaufanego wystawcy.

## Co dać innym

Tylko plik **`dist\MIDE.exe`**: DLL menu, manifest, podpisany pakiet `MIDE.msix` i certyfikat `MIDE.cer`
są w nim wbudowane. Odbiorca uruchamia program i klika ⚙ → **Zaufaj i zainstaluj**
(albo **Zainstaluj i dodaj do menu**), albo wpisuje w konsoli:

```powershell
.\MIDE.exe --install
```

`--install` przy certyfikacie własnym od razu prosi o zgodę administratora. `--no-trust` pomija tę
prośbę (wpis zostanie wtedy w „Pokaż więcej opcji”, chyba że jest włączony tryb dewelopera).
Odinstalowanie (⚙ → **Odinstaluj**, Ustawienia → Aplikacje albo `MIDE.exe --uninstall`) usuwa też
certyfikat z zaufanych – to znowu jedno okno UAC.

---

## Sposób 1: certyfikat własny (samopodpisany) – darmowy

```powershell
.\build.ps1 -SelfSigned -Version 1.0.0
```

- Przy pierwszym uruchomieniu skrypt tworzy certyfikat do podpisywania kodu **CN=MIDE**
  w `Cert:\CurrentUser\My` (ważny 5 lat, klucz RSA 3072). Kolejne kompilacje używają tego samego.
  Inną nazwę wystawcy ustawisz przez `-Publisher "CN=Twoja nazwa"`.
- Podpisywane są: `MIDEShell.dll`, `MIDE.msix` i `MIDE.exe` (SHA-256, ze znacznikiem czasu).
- Na swoim komputerze możesz od razu zainstalować i zaufać certyfikatowi:

  ```powershell
  .\build.ps1 -SelfSigned -Install -TrustCert
  ```

### Co oznacza „zaufaj certyfikatowi”

MIDE dodaje `MIDE.cer` (sam certyfikat, bez klucza prywatnego) do magazynu **Zaufane osoby**
(`LocalMachine\TrustedPeople`) – tak jak robi to `certutil -addstore TrustedPeople MIDE.cer`. Ten magazyn
nie jest urzędem certyfikacji, nie wystawia innych certyfikatów, ale komputer będzie ufał **wszystkim**
pakietom i programom podpisanym tym kluczem. Dlatego klucz prywatny musi zostać tylko u Ciebie.

### Kopia zapasowa klucza – zrób ją od razu

Gdy stracisz klucz (reinstalacja Windows, nowy komputer), nowy certyfikat będzie miał inny odcisk,
a każdy użytkownik będzie musiał zaufać mu od nowa. Eksport z kluczem prywatnym:

```powershell
$c = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert | Where-Object Subject -EQ 'CN=MIDE' | Sort-Object NotAfter -Descending | Select-Object -First 1
Export-PfxCertificate -Cert $c -FilePath 'D:\Bezpieczne\MIDE-podpis.pfx' -Password (Read-Host 'Hasło do pliku .pfx' -AsSecureString)
```

Plik `.pfx` trzymaj **poza folderem projektu** (nie wrzucaj go do repozytorium ani nikomu nie wysyłaj),
np. na zaszyfrowanym dysku albo w menedżerze haseł.

Na innym komputerze do budowania:

```powershell
Import-PfxCertificate -FilePath 'D:\Bezpieczne\MIDE-podpis.pfx' -CertStoreLocation Cert:\CurrentUser\My -Password (Read-Host 'Hasło' -AsSecureString)
.\build.ps1 -SelfSigned
```

albo bez importu: `.\build.ps1 -PfxPath 'D:\Bezpieczne\MIDE-podpis.pfx'` (zapyta o hasło).

---

## Sposób 2: kupiony certyfikat do podpisywania kodu (OV)

Wystawcy to m.in. Certum (polski, ma też tańszą ofertę dla twórców open source), Sectigo, DigiCert,
SSL.com. Od czerwca 2023 klucz prywatny takiego certyfikatu musi być na sprzętowym tokenie USB,
karcie albo w chmurowym HSM, więc nie dostaniesz zwykłego pliku `.pfx`. Po zainstalowaniu sterownika
tokenu (albo aplikacji chmurowej, np. Certum SimplySign Desktop) certyfikat jest widoczny w magazynie
Windows:

```powershell
Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert | Format-List Subject, Thumbprint, NotAfter
```

Budowanie z odciskiem (`Thumbprint`) z powyższej listy:

```powershell
.\build.ps1 -CertThumbprint 0123456789ABCDEF0123456789ABCDEF01234567 -Version 1.0.0
```

Nazwa wydawcy w pakiecie jest brana z certyfikatu automatycznie. Token może prosić o PIN przy każdym
z trzech podpisów (DLL, MSIX, EXE).

---

## Sposób 3: Azure Trusted Signing

Usługa Microsoftu z abonamentem miesięcznym. Certyfikaty są zaufane przez Windows, a kluczem
zarządza Azure. Dostępność dla osób prywatnych zależy od kraju – przed założeniem konta sprawdź
w dokumentacji, czy obejmuje Polskę (dla firm z UE jest dostępna). Microsoft może też zmienić nazwę usługi.

1. W portalu Azure: konto Trusted Signing → weryfikacja tożsamości → profil certyfikatu **Public Trust**.
2. Zainstaluj .NET 8 Runtime oraz pakiet NuGet `Microsoft.Trusted.Signing.Client`.
   Potrzebny plik to `bin\x64\Azure.CodeSigning.Dlib.dll` z tego pakietu.
3. Utwórz `metadata.json` (adres regionu z portalu):

   ```json
   {
     "Endpoint": "https://weu.codesigning.azure.net",
     "CodeSigningAccountName": "nazwa-konta",
     "CertificateProfileName": "nazwa-profilu"
   }
   ```

4. Zaloguj się (`az login`) i zbuduj:

   ```powershell
   .\build.ps1 -AzureMetadata .\metadata.json -AzureDlib 'C:\…\bin\x64\Azure.CodeSigning.Dlib.dll' -Publisher 'CN=Jan Kowalski, O=Jan Kowalski, L=Kraków, C=PL' -Version 1.0.0
   ```

`-Publisher` musi być **dokładnie** równy polu „Podmiot” certyfikatu z profilu (kolejność i spacje też).
Jeśli się nie zgadza, budowanie zatrzyma się na podpisywaniu `MIDE.msix` – wtedy DLL jest już
podpisana i poprawną wartość odczytasz z niej:

```powershell
(Get-AuthenticodeSignature shellext\out\MIDEShell.dll).SignerCertificate.Subject
```

---

## Wersje

`-Version 1.2.0` ustawia wersję programu (Ustawienia → Aplikacje, okno ⚙) i pakietu (`1.2.0.0`).
Zwiększaj ją przy każdym wydaniu, które komuś dajesz.

## Sprawdzenie podpisu

```powershell
Get-AuthenticodeSignature dist\MIDE.exe | Format-List Status, StatusMessage, SignerCertificate
```

Przy certyfikacie własnym `Status` to `UnknownError` („…certyfikat główny, który nie jest zaufany”) –
to normalne: Windows nie ufa mu jako urzędowi certyfikacji, a do instalacji pakietu wystarcza
„Zaufane osoby”. Przy certyfikacie kupionym lub z Azure powinno być `Valid`.

## Cofnięcie zaufania i usunięcie certyfikatu

- Na komputerach użytkowników: odinstalowanie MIDE usuwa certyfikat z zaufanych. Ręcznie (konsola
  administratora): `certutil -delstore TrustedPeople <odcisk>`.
- Na komputerze do budowania: `Remove-Item Cert:\CurrentUser\My\<odcisk>` (najpierw kopia zapasowa).

## Problemy

| Komunikat | Przyczyna i rozwiązanie |
|---|---|
| `0x800B0109` przy instalacji pakietu | Windows nie ufa certyfikatowi – kliknij **Zaufaj i zainstaluj** albo `--install` bez `--no-trust` |
| `publisher name … must match the subject` (signtool) | `-Publisher` różni się od podmiotu certyfikatu (zob. Azure wyżej) |
| błąd serwera znacznika czasu | brak internetu – `-TimestampUrl <inny serwer>` albo `-NoTimestamp` (podpis bez znacznika czasu przestaje być ważny razem z certyfikatem) |
| `Nie znaleziono signtool.exe / makeappx.exe` | doinstaluj Windows SDK (Visual Studio Installer → Pojedyncze składniki → Windows SDK) |
