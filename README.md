# privet@ndrei

VPN-туннель до собственного сервера: WireGuard поверх DTLS-SRTP через TURN-релеи. Сервер ставится одним пакетом на Debian, доступ выдаётся ссылкой, на телефоне её достаточно вставить.

| Часть | Состояние | Где |
|---|---|---|
| Сервер для Debian и Ubuntu, управление из терминала и Telegram | работает | [server/](server/README.md) |
| Приложение для Android 7+ | работает | [android/](android/README.md) |
| Приложение для iPhone | 0.3, проверяется в TestFlight | [ios/](ios/README.md) |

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

## Авторы и лицензия

[Конфиденциальность](PRIVACY.md). [GPL-3.0](LICENSE). Основано на [vk-turn-proxy-ios](https://github.com/anton48/vk-turn-proxy-ios) и [vk-turn-proxy](https://github.com/anton48/vk-turn-proxy) (anton48) и на исходном [vk-turn-proxy](https://github.com/cacggghp/vk-turn-proxy) (cacggghp). Подробно: [NOTICE](NOTICE), изменения: [CHANGES.md](CHANGES.md), библиотеки: [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt).

Раздаёте приложение или пакет другим — дайте им и исходный код той же версии: этого требует GPL.

Разработчикам: [DEVELOPING.md](DEVELOPING.md).
