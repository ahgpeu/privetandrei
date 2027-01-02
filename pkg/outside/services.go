// SPDX-License-Identifier: MIT

package outside

import "strings"

// Service is one of the ready exclusions. In the list of sites "@" and its ID stand for all
// its names; Names refuses that, so nobody types it. The apps keep what the user has switched
// off by ID: an ID once released stays, and a service added later comes switched on.
type Service struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Note  string `json:"note"`
	names string
}

// Services are in the order they are shown.
var Services = []Service{
	{"gosuslugi", "Госуслуги", "", "gosuslugi.ru gu-st.ru"},
	{"nalog", "Налоговая", "Сайт и личный кабинет", "nalog.ru nalog.gov.ru"},
	{"npd", "Мой налог", "Для самозанятых", "lknpd.nalog.ru npd.nalog.ru"},
	{"yandex", "Яндекс", "", "yandex ya.ru ya.cc yandex.ru yandex.com yandex.net yandex.st yandex.market yandex.travel yandex.taxi yandex-bank.net yastatic.net yastat.net clstorage.net naydex.net kinopoisk.ru"},
	{"max", "MAX", "", "max.ru oneme.ru okcdn.ru mycdn.me"},
	{"vk", "VK", "", "vk.com vk.ru vk.me vk.cc vk.link vk.company vkontakte.ru vk-portal.net vk-apps.com vk-cdn.net cdn-vk.ru vkcdnservice.com vkmessenger.com userapi.com " +
		"vkuser.net vkusercdn.ru vkuserphoto.ru vkuservideo.ru vkuservideo.net vkuservideo.com vkuseraudio.ru vkuseraudio.net vkuseraudio.com vkuserlive.net vkuserlive.com vkvideo.ru okcdn.ru mycdn.me"},
	{"avito", "Авито", "", "avito.ru avito.st"},
	{"wildberries", "Wildberries", "", "wildberries.ru wb.ru rwb.ru wbbasket.ru wb-basket.ru wbstatic.net wbcontent.net wbpay.ru paywb.ru wb-bank.ru"},
	{"ozon", "Ozon", "", "ozon.ru ozone.ru ozon.com ozonusercontent.com ozonru.me"},
}

// nameSet says of a name whether it goes past the VPN, and so do the names under it that are not in the set themselves.
type nameSet map[string]bool

// services sets the names of every service by whether "@ID" is in list. The switched off ones
// are there too: «Мой налог» is under nalog.ru, and stays in the VPN when it alone is off.
func (s nameSet) services(list []string) {
	on := map[string]bool{}
	for _, n := range list {
		on[n] = true
	}
	for _, v := range Services {
		for _, n := range strings.Fields(v.names) {
			s[n] = s[n] || on["@"+v.ID] // two services may share a name
		}
	}
}

func (s nameSet) has(name string) bool {
	for {
		if on, ok := s[name]; ok {
			return on
		}
		_, up, ok := strings.Cut(name, ".")
		if !ok {
			return false
		}
		name = up
	}
}
