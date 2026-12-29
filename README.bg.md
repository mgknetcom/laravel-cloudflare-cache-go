# Изчистване на кеша на Cloudflare от Laravel Go (бета)

[English](README.md) | **Български**

[![Latest version](https://img.shields.io/github/v/release/mgknetcom/laravel-cloudflare-cache-go?style=flat-square)](https://github.com/mgknetcom/laravel-cloudflare-cache-go/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/mgknetcom/laravel-cloudflare-cache-go.svg)](https://pkg.go.dev/github.com/mgknetcom/laravel-cloudflare-cache-go)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE.md)

> Пакетът е в бета тестване. Интерфейсът може да се промени.

Изчистване на кеша на Cloudflare за една зона от приложение на [Laravel Go](https://github.com/laravel/go-framework):
всичко, адреси, тагове, хостове или префикси. Изчистването става веднага или от опашката; „изчисти
всичко“ се събира, така че много поводи в рамките на минута пращат една заявка. Отговорите могат да
носят тагове за кеша, а фалшивият вариант улеснява тестовете.

Това е версията за Go на [mgknetcom/laravel-cloudflare-cache](https://github.com/mgknetcom/laravel-cloudflare-cache)
и пази нейното поведение, настройки и имена. Заявките минават през HTTP клиента на Laravel Go, така че
настройките на приложението, трасирането и фалшивите отговори на `httpclienttest` важат и за тях.

## Инсталиране

Нужни са Go 1.27 или по-нов и Laravel Go `go.laravel.com v0.7.0` или по-нов.

```sh
go get github.com/mgknetcom/laravel-cloudflare-cache-go
```

Пакетът се включва изрично в `bootstrap/app.go`:

```go
import (
    cloudflarecache "github.com/mgknetcom/laravel-cloudflare-cache-go"
    laravel "go.laravel.com"
)

func Options() laravel.Options {
    return laravel.Options{
        Packages: []laravel.Package{cloudflarecache.New()},
    }
}
```

## Настройки

```dotenv
CLOUDFLARE_CACHE_ZONE_ID=your-zone-id
CLOUDFLARE_CACHE_API_TOKEN=your-api-token
```

Нищо не се праща към Cloudflare, докато и двете не са зададени, така че локалната и тестовата среда не
искат ключове.

| Env | По подразбиране | Значение |
|---|---|---|
| `CLOUDFLARE_CACHE_ENABLED` | `true` | Общ ключ. Изчистването се пропуска и докато липсва зона или токен. |
| `CLOUDFLARE_CACHE_ZONE_ID` | | Zone ID от прегледа на домейна в Cloudflare. |
| `CLOUDFLARE_CACHE_API_TOKEN` | | API токен, виж по-долу. Никога не влиза в задачи, логове или съобщения за грешка. |
| `CLOUDFLARE_CACHE_BASE_URL` | `https://api.cloudflare.com/client/v4` | Адрес на API. |
| `CLOUDFLARE_CACHE_TIMEOUT` | `10` | Секунди за една HTTP заявка. |
| `CLOUDFLARE_CACHE_RETRIES` | `2` | Допълнителни опити при грешка във връзката, 429 и 5xx. Заглавката `Retry-After` се спазва. |
| `CLOUDFLARE_CACHE_RETRY_SLEEP_MS` | `500` | Пауза между опитите. |
| `CLOUDFLARE_CACHE_QUEUE_CONNECTION` | на приложението | Връзка за опашката. |
| `CLOUDFLARE_CACHE_QUEUE` | на връзката | Име на опашката. |
| `CLOUDFLARE_CACHE_QUEUE_TRIES` | `5` | Опити на задачата (паузи 10s, 1m, 5m). |
| `CLOUDFLARE_CACHE_BATCH_SIZE` | `30` | Елементи в една заявка (лимитът на повечето планове). |
| `CLOUDFLARE_CACHE_DEBOUNCE` | `60` | Секунди, които „изчисти всичко“ от опашката чака; другите извиквания в това време се сливат с него. |

Стойност, която не се чете, размер на партида под 1 или отрицателен брой опити спират приложението при
стартиране. Настройките може да се сменят и в кода; функциите се изпълняват след прочитането на средата:

```go
cloudflarecache.New(func(cfg *cloudflarecache.Config) {
    cfg.BatchSize = 500             // Enterprise позволява 500 адреса в заявка
    cfg.TagHeader = "Cache-Tag"     // заглавка на отговора за таговете
    cfg.TagOnlyCacheable = true     // без отговори с "private" или "no-store"
    cfg.SiteURL = "https://www.example.com" // за пътищата, по подразбиране APP_URL
})
```

### API токен

В Cloudflare: My Profile, API Tokens, Create Token, Create Custom Token, с:

- Права: **Zone > Cache Purge > Purge** и **Zone > Zone > Read** (само за `cloudflare-cache:verify`).
- Zone Resources: **Include > Specific zone >** вашият домейн.

Нищо друго. Проверка: `laravel cloudflare-cache:verify`.

## Използване

`cloudflarecache.From(r)` връща услугата в обработчик; задача, слушател или команда подават своя `ctx`.

```go
cache := cloudflarecache.From(r)

result, err := cache.PurgeEverything(r)
result, err = cache.PurgeURLs(r, "https://www.example.com/ads", "/ad/15-bike") // пътят се слепва с APP_URL
result, err = cache.PurgeTags(r, "cat-45", "user-7")
result, err = cache.PurgeHosts(r, "static.example.com")
result, err = cache.PurgePrefixes(r, "www.example.com/blog")
```

Адресите се пращат така, както ги вижда кешът: схема и хост с малки букви, punycode за международни
домейни, кодирани с проценти не-ASCII знаци и интервали в пътя и заявката, без `#фрагмент` и без
потребител и парола. Входът се изчиства, проверява и без повторения (таговете без значение от главни и
малки букви, както прави Cloudflare), а дългите списъци се делят на заявки по `BatchSize`. Всяко
извикване връща `Result` с `OK`, `Skipped`, `IDs` (номерата на Cloudflare), `Messages`, `Requests` и
изчистените `Items`. Когато пакетът е изключен или списъкът е празен, нищо не се праща и `Skipped` е
true. Ако по-късна партида се провали, грешката идва с `Result` с приетите дотогава партиди; ново
изпращане праща всички партиди отначало.

Грешки, всички с `errors.Is` и `errors.As`:

- `*InvalidTargetError` (`ErrInvalidTarget`): стойност, която Cloudflare би отказал, преди каквато и да е заявка.
- `*APIError` (`ErrAPI`): Cloudflare върна грешка. Има `Status`, `Errors` (код и съобщение), `Codes()` и `HasCode()`.
- `*UnreachableError` (`ErrUnreachable`): няма отговор. Прекъснат или изтекъл контекст отговаря и на
  `context.Canceled` или `context.DeadlineExceeded`.
- `ErrNotConfigured`: заявка без зона или токен.

Токенът никога не се появява в грешка, в лог или в изхода на `fmt` за услугата.

Изчистването по таг, хост и префикс дълго беше само за Enterprise, а после Cloudflare го отвори за
повече планове. Проверете дали планът ви го позволява и какви са лимитите в
[документацията на Cloudflare](https://developers.cloudflare.com/cache/how-to/purge-cache/).

## Опашка

```go
queued, err := cloudflarecache.From(r).Queue().PurgeURLs(r, "/ads")
queued, err = cloudflarecache.From(r).Queue().PurgeEverything(r)
```

Всяко извикване проверява входа веднага и пуска `PurgeJob`, която пази само вида, списъка и
настройките за повторен опит, никога токена или зоната. Изчистването на списък е уникална задача:
същият списък не се слага отново, докато чака или се изпълнява, и извикването връща `false`. „Изчисти
всичко“ от опашката е събираща задача: чака `CLOUDFLARE_CACHE_DEBOUNCE` секунди и извикванията в това
време стават една заявка (най-много една на прозорец, дори при постоянни поводи). Неуспешна задача се
опитва отново с паузи; крайният неуспех се записва като предупреждение без токена. Уникалните и
събиращите задачи искат общ кеш (`database` или `redis`) между пускащите и работниците.

## Команди

```sh
laravel cloudflare-cache:purge --all
laravel cloudflare-cache:purge --url /ads --url /ad/15-bike --tag cat-45 --sync
laravel cloudflare-cache:purge --host static.example.com --prefix www.example.com/blog
laravel cloudflare-cache:verify
```

`purge` слага на опашката по подразбиране; `--sync` праща веднага. Грешна комбинация от опции излиза
с код 2. `verify` проверява, че токенът е активен (`/user/tokens/verify`) и може да чете зоната
(`/zones/{zone}`), излиза с код 1, ако някоя проверка не мине, и никога не печата токена. Токен на акаунт
се проверява на друг адрес, така че за него важи само проверката на зоната.

## Тагове за кеша

Сложете таг на отговора, докато се строи, и изчиствайте по таг, когато данните се променят:

```go
// маршрути
route.Get("/ads", ads.Index).Middleware(cloudflarecache.AddCacheTags{Tags: []string{"ads"}})

// в обработчика или в каквото той подаде r
if err := cloudflarecache.Tag(r, "cat-45", "user-7"); err != nil {
    return web.Fail(err)
}

// когато обява в категория 45 се промени
_, err := cloudflarecache.From(ctx).Queue().PurgeTags(ctx, "cat-45")
```

Междинният слой `AddCacheTags` записва събраните тагове и своите `Tags` в заглавката `Cache-Tag`,
разделени със запетая, без повторения и отрязани до 16 KB, колкото чете Cloudflare. Прави го само за
успешни GET и HEAD отговори, които споделен кеш може да пази (без `private` или `no-store`); задайте
`TagOnlyCacheable` на `false`, ако Cache Rule в Cloudflare пренебрегва заглавките от сървъра. Cloudflare
маха заглавката, преди отговорът да стигне до посетителя.

## Тестове

```go
import "github.com/mgknetcom/laravel-cloudflare-cache-go/cloudflarecachetest"

client := tests.New(t)
purges := cloudflarecachetest.New(t, client)

// ... кодът, който се тества ...

purges.AssertPurgedURLs("/ads")
purges.AssertPurgedTags("cat-45")
purges.AssertPurgedHosts("static.example.com")
purges.AssertPurgedPrefixes("www.example.com/blog")
purges.AssertPurgedEverything()
purges.AssertNothingPurged()
```

Фалшивият вариант не праща нищо, работи без ключове, пак проверява входа и записва всяко изчистване
(`Purges()`). Изчистванията от опашката се записват, когато задачата им се изпълни, което в тестовете е
веднага; самото пускане се проверява с `queuetest`. `FailWith(err)` проваля следващите изчиствания. За
тест на ниво HTTP фалшифицирайте API на Cloudflare с `httpclienttest`.

## Разлики с пакета за PHP

- Няма фасада и автоматично откриване: пакетът се включва в `bootstrap/app.go`, а услугата се взима с `cloudflarecache.From(ctx)`.
- `purge_on_cache_flush` не е пренесено: Laravel Go няма събитие за `cache:clear` или `cache.Flush`.
  Извикайте `cloudflarecache.From(ctx).Queue().PurgeEverything(ctx)` там, където чистите кеша.
- Тагове, подадени на `Tag` извън `AddCacheTags`, се проверяват и изпускат, защото няма отговор, в който
  да се запишат (`WithTags` дава контекст, който ги събира).
- Изчистването на списък остава уникално и докато задачата му се изпълнява, не само докато чака
  (уникалните задачи на Laravel Go).
- Събиращото „изчисти всичко“ пази последното извикване в прозореца вместо първото; резултатът е
  същата една заявка.
- Отговор 429 или 503 с `Retry-After` чака колкото иска заглавката, в рамките на времето за заявка.

## Бележка за Cloudflare

Cloudflare не кешира HTML по подразбиране. За да кешира публичните страници, добавете Cache Rule
(Caching, Cache Rules), което ги прави годни за кеш, и прескачане на кеша при бисквитка за сесия или
вход, така че влезлите потребители никога не получават споделена страница. Дръжте `Cache-Control` от
сървъра кратък (например `public, max-age=60`) и изчиствайте при промени с този пакет.

## Разработка на пакета

Не е нужно Go да е инсталиран: всички проверки вървят в Docker.

```sh
git config core.hooksPath .githooks   # веднъж за всяко копие: `make check` преди всеки push
make check   # gofmt, go vet, go mod tidy -diff, staticcheck, go test -race, govulncheck, без дълги тирета
make fmt     # форматиране на кода
make deps    # по-нови версии на преките зависимости и известни уязвимости
```

GitHub Actions работи само за pull request, етикети за версия и ръчно. Етикет `vX.Y.Z` пуска
проверките и създава GitHub Release с раздела на тази версия от `CHANGELOG.md`.

## Сигурност

Съобщете за уязвимост лично, не в публичен issue: [SECURITY.md](SECURITY.md).

## Лиценз

MIT. Виж [LICENSE.md](LICENSE.md).
