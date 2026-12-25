# privet@ndrei

VPN-туннель до собственного сервера: WireGuard поверх DTLS-SRTP через TURN-релеи. Сервер ставится одним пакетом на Debian, доступ выдаётся ссылкой, на телефоне её достаточно вставить.

| Часть | Состояние | Где |
|---|---|---|
| Сервер для Debian и Ubuntu, управление из терминала и Telegram | работает | [server/](server/README.md) |
| Приложение для Android 7+ | работает | [android/](android/README.md) |
| Приложение для iPhone | собирается, на iPhone ещё проверяется | [ios/](ios/README.md) |

## Быстрый старт

1. На странице [Releases](../../releases/latest) скачайте на сервер `privetandrei-server_amd64.deb` (для ARM — `_arm64`) и установите:

   ```bash
   sudo apt install --no-install-recommends ./privetandrei-server_amd64.deb
   ```
   ```bash
   sudo privet setup
   ```
2. Заведите клиента, в ответ придёт ссылка `privetandrei://…`:

   ```bash
   sudo privet add vasya
   ```
3. На телефон поставьте `privetandrei.apk` оттуда же, в приложении откройте «Настройки» → «Вставить ссылку» и нажмите большую кнопку. Инструкция, которую можно переслать: [android/FRIENDS.md](android/FRIENDS.md).

## Сборка и выпуск

GitHub собирает пакеты и APK на каждый push ([build.yml](.github/workflows/build.yml)). Тег `vX.Y` выпускает релиз. Перед тегом увеличьте `versionCode` и `versionName` в [android/app/build.gradle.kts](android/app/build.gradle.kts).

APK подписывается ключом из секрета `ANDROID_KEYSTORE_B64`. Ключ должен оставаться одним и тем же, иначе обновления не встанут поверх установленных приложений.

## Обновление из оригиналов

Ядро клиента, оставленное на своих местах, берётся из [anton48/vk-turn-proxy-ios](https://github.com/anton48/vk-turn-proxy-ios), сервер — из [anton48/vk-turn-proxy](https://github.com/anton48/vk-turn-proxy). Из текста ядра убраны эмодзи (`tools/declutter.py`), поэтому после слияния скрипт запускают снова:

```bash
git fetch https://github.com/anton48/vk-turn-proxy-ios main && git merge --no-commit -X theirs FETCH_HEAD; python3 tools/declutter.py .
```
```bash
git subtree pull --prefix=server/core --squash https://github.com/anton48/vk-turn-proxy ТЕГ
```

`-X theirs` в спорных местах берёт версию оригинала. Перед коммитом сверьте наши правки в пяти файлах: `VKTurnProxy/PacketTunnel/PacketTunnelProvider.swift`, `VKTurnProxy/VKTurnProxy/SharedLogger.swift`, `WireGuardBridge/go.mod`, `go.sum` и `include/wireguard_turn.h`.

## Авторы и лицензия

[Конфиденциальность](PRIVACY.md). [GPL-3.0](LICENSE). Основано на [vk-turn-proxy-ios](https://github.com/anton48/vk-turn-proxy-ios) и [vk-turn-proxy](https://github.com/anton48/vk-turn-proxy) (anton48) и на исходном [vk-turn-proxy](https://github.com/cacggghp/vk-turn-proxy) (cacggghp). Подробно: [NOTICE](NOTICE), изменения: [CHANGES.md](CHANGES.md), библиотеки: [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt) (после смены зависимостей обновить: `tools/licenses.sh`).

Раздаёте приложение или пакет другим — дайте им и исходный код той же версии: этого требует GPL.
