# privet@ndrei для iPhone

Та же программа, что в [android/](../android/README.md): серверы, ссылки `privetandrei://`, звонки WorkSpace без входа в VK. iOS 16 и новее.

| Часть | Откуда |
|---|---|
| Экраны и управление туннелем, `App/` | свои |
| Серверы, ссылки, подготовка звонков | общий с Android код: [android/bridge/call.go](../android/bridge/call.go), вызывается через `appCall` |
| Туннель (расширение) | оригинал, `../VKTurnProxy/PacketTunnel`, собирается из тех же файлов |

**Состояние:** на Mac ещё не собиралось. Логика проверена на Linux (`./ios/check/run.sh`: настоящий код против имитации VPN), экраны и туннель на iPhone не проверены.

## Сборка

Нужен Mac с Xcode 16 или новее и [Homebrew](https://brew.sh).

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

1. `DEVELOPMENT_TEAM` в `project.yml`: свой Team ID (developer.apple.com, Membership), потом снова `xcodegen generate`.
2. Подключить iPhone и нажать Run. Xcode сам заведёт `app.privetandrei`, `app.privetandrei.tunnel`, группу `group.app.privetandrei` и права.
3. Если идентификатор занят: поменять его в `project.yml`, в обоих `.entitlements` и `providerBundleIdentifier` в `App/Tunnel.swift`.

**Друзьям (ad-hoc, до 100 iPhone в год):** добавить UDID телефонов на developer.apple.com (Devices), затем в Xcode Product > Archive > Distribute App > Release Testing.

## Что проверить на первом iPhone

- Подключение к серверу WRAP-A, сайты открываются, счётчики растут.
- Wi-Fi → сотовая сеть → Wi-Fi: туннель восстанавливается.
- Ночь с включённым туннелем: утром работает (память расширения ограничена ~50 МБ).
- Переключение сервера на ходу, ссылка из Telegram, лог через «Поделиться».

## Чем отличается от Android

- Если звонок умер посреди сеанса, Android сам готовит новый. Здесь нужно отключить и подключить снова: экран об этом скажет через 90 секунд без связи.
- При включении из настроек iOS, а не из приложения, звонок не проверяется: берётся последний.
- Схему `vkturnproxy://` приложение не перехватывает, чтобы не мешать оригиналу. Такие ссылки принимаются через «Вставить из буфера».
