# privet@ndrei для iPhone

Та же программа, что в [android/](../android/README.md): серверы, ссылки `privetandrei://`, звонки WorkSpace без входа в VK. iOS 16 и новее.

| Часть | Откуда |
|---|---|
| Экраны и управление туннелем, `App/` | свои |
| Серверы, ссылки, подготовка звонков | общий с Android код: [android/bridge/call.go](../android/bridge/call.go), вызывается через `appCall` |
| Туннель (расширение) | оригинал, `../VKTurnProxy/PacketTunnel`, собирается из тех же файлов |

**Состояние:** собирается на Mac и на GitHub, подписывается и ставится на iPhone. Логика проверена на Linux (`./ios/check/run.sh`: настоящий код против имитации VPN). Туннель на iPhone 17e (iOS 27) подключается; смена сети и ночь с туннелем ещё не проверены.

Вид общий с Android: цвета в `App/Look.swift` те же, что в `android/app/src/main/res/values/themes.xml`, сборка на GitHub их сравнивает.

## Сборка

Нужен Mac с Xcode 26 или новее (более старые App Store Connect не принимает) и [Homebrew](https://brew.sh).

```bash
brew install go@1.26 xcodegen
```
```bash
export PATH="$(brew --prefix go@1.26)/bin:$PATH" && make -C WireGuardBridge
```
```bash
cd ios && xcodegen generate && open PrivetAndrei.xcodeproj
```

**Симулятор, без аккаунта Apple:** выбрать любой iPhone и нажать Run. Видны все экраны, серверы и лог. VPN в симуляторе не работает.

**iPhone:** нужен платный аккаунт Apple Developer. Бесплатный не даёт права Network Extension.

1. Свой Team ID (developer.apple.com, Membership) выбрать в Xcode: Signing & Capabilities, у обеих целей. В `project.yml` его не записывать, если правки пойдут в общий репозиторий.
2. Подключить iPhone и нажать Run. Xcode сам заведёт `app.privetandrei`, `app.privetandrei.tunnel`, группу `group.app.privetandrei` и права.
3. Если идентификатор занят: поменять его в `project.yml`, в обоих `.entitlements` и `providerBundleIdentifier` в `App/Tunnel.swift`.

**TestFlight:** перед каждой новой отправкой увеличить `CURRENT_PROJECT_VERSION` в `project.yml`, затем Product > Archive > Distribute App > App Store Connect.

**Друзьям (ad-hoc, до 100 iPhone в год):** добавить UDID телефонов на developer.apple.com (Devices), затем в Xcode Product > Archive > Distribute App > Release Testing.

## Что проверить на первом iPhone

- Подключение к серверу WRAP-A, сайты открываются, счётчики растут.
- Wi-Fi → сотовая сеть → Wi-Fi: туннель восстанавливается.
- Ночь с включённым туннелем: утром работает (память расширения ограничена ~50 МБ).
- Переключение сервера на ходу, ссылка из Telegram, лог через «Поделиться».

## Чем отличается от Android

- Нет «Приложения мимо VPN»: iOS не позволяет обычному приложению выбирать, какие программы идут мимо туннеля.
- Если звонок умер посреди сеанса, Android сам готовит новый. Здесь нужно отключить и подключить снова: экран об этом скажет через 90 секунд без связи.
- При включении из настроек iOS, а не из приложения, звонок не проверяется: берётся последний.
- Схему `vkturnproxy://` приложение не перехватывает, чтобы не мешать оригиналу. Такие ссылки принимаются через «Вставить из буфера».
