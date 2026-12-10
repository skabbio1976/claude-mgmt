# claude-mgmt

En terminalapp som listar Claude Code-sessioner från alla projekt.

- Välj en session och tryck Enter för att återuppta den i mappen där den startades.
- Markera flera och flytta dem till papperskorgen eller arkivet i ett svep.

Den är byggd efter samma idé som claude-resume, men kan hantera flera sessioner på en gång.

## Bygga

```sh
go build -o claude-mgmt .
cp claude-mgmt ~/.local/bin/    # eller: go install .  (hamnar i ~/go/bin)
```

Kräver Go 1.24.

## Användning

```sh
claude-mgmt          # alla projekt
claude-mgmt -l       # bara sessioner under mappen du står i
claude-mgmt --fork   # Enter forkar i stället för att återuppta
```

**Raderna:** varje rad visar

- markering och `●` om sessionen är öppen i en körande Claude Code,
- senast aktiv,
- projektmapp och git-gren,
- storlek, där sidofilerna räknas med,
- titel.

**Titeln** är i första hand namnet från `/rename`. Finns inget sådant används Claude Codes egen titel, och annars den första prompten. Tomma sessioner (bara `/rename` eller liknande) visas grå.

**Förhandsvisningen** visar mapp, datum, id, första och senaste prompt och senaste svar. Den visar också hur många dagar som är kvar innan Claude Code själv rensar sessionen; den raden blir röd den sista veckan.

| Tangent | Gör |
|---|---|
| ↑ ↓, j k, PgUp PgDn, g G | flytta |
| mellanslag | markera eller avmarkera och gå ner |
| `*` | markera eller avmarkera alla synliga |
| Enter | återuppta (i arkivet och papperskorgen återställs sessionen först) |
| `f` | forka: en ny session med en kopia av historiken, se nedan |
| `d` | flytta till papperskorgen |
| `a` | arkivera |
| `r` | återställ (i arkivet och papperskorgen) |
| `T` | töm papperskorgen (i papperskorgsvyn); raderar allt i den för gott |
| `/` | sök; alla ord ska finnas i titel, mapp, gren, prompter eller id. Enter behåller filtret, Esc tar bort det |
| Tab, Shift+Tab | byt vy: Sessioner, Arkiv, Papperskorg |
| `l` | växla mellan alla projekt och bara aktuell mapp |
| `s` | sortera efter senast aktiv eller storlek |
| `p` | visa eller dölj förhandsvisningen |
| Esc | rensa sökningen, sedan markeringarna |
| `q`, Ctrl+C | avsluta |

`d` och `a` gäller de markerade sessionerna, även de som sökningen döljer just nu. Statusraden säger hur många som är dolda. Är inget markerat gäller de raden under markören.

Innan något flyttas frågar appen och visar vilka sessioner det gäller. Svara `j` eller `n`.

## Forka

`f` startar Claude Code med `claude --resume <id> --fork-session` i sessionens mapp. Claude Code skapar då en ny session med en kopia av historiken. Originalet lämnas orört och finns kvar i listan.

- **Öppna sessioner:** det går att forka en session som är öppen i en annan terminal, eftersom forken får ett eget id och aldrig skriver i originalet. Enter vägrar för sådana sessioner och hänvisar till `f`.
- **Arkivet och papperskorgen:** där återställs sessionen först, precis som med Enter, eftersom Claude Code bara hittar sessioner i sin egen katalog.
- **`--fork`:** med den flaggan forkar Enter också. Det syns i övre högra hörnet.

## Vad som flyttas

En session består av upp till fyra delar. Alla flyttas tillsammans och får samma relativa sökväg på det nya stället:

```
projects/<projektmapp>/<id>.jsonl    själva samtalet
projects/<projektmapp>/<id>/         titelfil, subagenter, verktygsresultat
file-history/<id>/                   filversioner för /rewind
session-env/<id>/
```

**Det här rörs aldrig:**

- `projects/<projektmapp>/memory/`
- andra sessioner
- `history.jsonl`, `~/.claude.json`, `plans/` och `debug/`

**Flytten är säker:**

- Varje flytt är ett namnbyte inom samma filsystem. Ingenting kopieras och ingenting skrivs över.
- Finns något redan på målplatsen avbryts flytten för den sessionen.
- Om ett steg misslyckas flyttas de delar som hunnit flyttas tillbaka.
- En session som är öppen i en körande Claude Code går inte att markera eller flytta. Det kontrolleras igen precis innan flytten.

## Var sakerna hamnar

```
~/.local/share/claude-mgmt/trash/      papperskorgen   ($XDG_DATA_HOME/claude-mgmt/...)
~/.local/share/claude-mgmt/archive/    arkivet
```

- **Papperskorgen** töms automatiskt när claude-mgmt startar: det som legat där i mer än 30 dagar raderas för gott. Vill du inte vänta trycker du `T` i papperskorgsvyn, som tömmer den direkt. Appen frågar först och visar antal och storlek. Bara `j` bekräftar, inte Enter, eftersom det inte går att ångra.
- **Arkivet** töms aldrig. Claude Code raderar själv samtal som inte ändrats på `cleanupPeriodDays` dagar (standard 30), men det gäller bara `~/.claude`, så arkivet är rätt ställe för sådant du vill spara.
- **Återställda sessioner** får dagens datum som ändringstid. Annars kunde Claude Code rensa bort dem direkt.

Claude Code-katalogen är `$CLAUDE_CONFIG_DIR`, annars `~/.claude`. Använder du en annan katalog än `~/.claude` får den en egen papperskorg och ett eget arkiv under `~/.local/share/claude-mgmt/profiles/`. Då kan en session aldrig återställas till fel katalog.

Papperskorgen och arkivet måste ligga på samma filsystem som Claude Code-katalogen. Annars vägrar appen flytta och säger det.

## Begränsningar

- Byggd och testad på Linux. Den kompilerar för macOS men är inte provad där.
- Kräver en terminal. Det finns inga kommandon för skript.
- Gamla sessioner kan sakna mappuppgift. Mappar som tagits bort går inte att återuppta i; appen säger det i stället för att starta Claude Code.

## Test

```sh
go vet ./...
go test ./...
go test -race ./...
CLAUDE_MGMT_TEST_ROOT=~/.claude go test -run TestScanRealRoot -v   # läser riktiga sessioner, ändrar inget
```

Testerna bygger egna sessioner i temporära mappar. De rör aldrig `~/.claude`.

## Slutstatus

| Kod | Betydelse |
|---|---|
| 0 | klart |
| 1 | fel, till exempel att `claude` inte gick att starta |
| 2 | felaktig användning, eller ingen terminal |
