# Разработчикам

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

## Лицензии библиотек

После смены зависимостей обновите [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt): `tools/licenses.sh`.
