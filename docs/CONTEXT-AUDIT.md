# Audyt kontekstu i przekazywania danych

Sprawdzono70 kart, 173 bezpośrednie przekazania i 93 pakietów etapów. Pełny produkt nadal obejmuje70 zadań i484–756h; etapy porządkują sesje modelu, nie zwiększają scope ani nie oznaczają wykonania implementacji.

## Wynik
Największy starter ma szacunkowo **2095 tokenów**, a największy zestaw starter + detale aktywnego etapu + handoffy **3792**. Limity kategorii są pułapami. Nowa reguła ogranicza całe wejście do50% okna: przy16k i host3000 pozostaje5000 na wszystkie materiały robocze razem. Zmieścić trzeba także kod, role i historię; wymaga to pomiaru podczas implementacji. Po przekroczeniu agent powiadamia użytkownika i zapisuje checkpoint.

Wcześniejsze karty same nie były głównym problemem. Gdyby model otwierał całe wskazane dokumenty, scenariusz wynosiłby około **13987–26757** tokenów (mediana21254). To scenariusz ryzyka, nie pomiar faktycznego wykonania. Nowy starter ma około1037–2095 tokenów.

**Metoda:** UTF8 bytes/3, zaokrąglenie w górę. Brak zgodnego tokenizera w środowisku; wyniki są estymacją planistyczną, nie gwarancją limitu. Nie zmierzono nieistniejącego jeszcze kodu, fixture bodies, runtime handoffów ani rzeczywistego host overhead. T68 musi wykonać próbę na docelowym modelu.

## Zmiany
- Każda karta wskazuje własny manifest i packet zamiast pełnych dokumentów i kart poprzedników.
- 21 krawędzi to evidence gates; nie wymagają czytania implementacji producenta.
- Szersze karty mają nazwane etapy i checkpoints; T65 ma wire/auth, dispatch, composition/process. Cała karta done dopiero po pełnym gate.
- Trzy exports przekazują kontrakt, fixture i evidence przez URI/symbol/hash/version. Typy są doczytywane jako kompletna closure, bez kopiowania rozmowy.
- Handoff sprawdza required checks, aktualny revision, istnienie/hashes artefaktów, compatibility i acceptance. Ograniczenie summary nie ucina pliku źródłowego.

## Pomiar per karta
*Zapas dotyczy tylko spec/handoffs i jest miejscem na rzeczywiste role/skill lub dodatkowy fragment spec. Kod ma osobny budżet2500. Nie należy traktować zapasu jako zgody na przekroczenie pełnego okna modelu.*

| Karta | Etapy | Sama dawna karta ≈ | Całe wskazane docs ≈ | Największy starter ≈ | Aktywny etap+detale+handoffy ≈ | Zapas do4500* |
|---|---:|---:|---:|---:|---:|---:|
| [T01](contexts/T01.md) | 1 | 895 | 20834 | 1191 | 1191 | 3309 |
| [T02](contexts/T02.md) | 3 | 1121 | 21060 | 1382 | 1482 | 3018 |
| [T03](contexts/T03.md) | 1 | 1231 | 21170 | 1790 | 1890 | 2610 |
| [T04](contexts/T04.md) | 2 | 889 | 20828 | 1261 | 1361 | 3139 |
| [T05](contexts/T05.md) | 1 | 1293 | 21232 | 1622 | 2362 | 2138 |
| [T06](contexts/T06.md) | 1 | 1215 | 21154 | 1481 | 2221 | 2279 |
| [T07](contexts/T07.md) | 1 | 1305 | 21244 | 1550 | 2590 | 1910 |
| [T08](contexts/T08.md) | 1 | 914 | 20853 | 1209 | 1838 | 2662 |
| [T09](contexts/T09.md) | 1 | 1183 | 21122 | 1484 | 2213 | 2287 |
| [T10](contexts/T10.md) | 1 | 1158 | 21097 | 1443 | 2172 | 2328 |
| [T11](contexts/T11.md) | 1 | 1209 | 21148 | 1473 | 2178 | 2322 |
| [T12](contexts/T12.md) | 1 | 1230 | 21169 | 1463 | 2203 | 2297 |
| [T13](contexts/T13.md) | 1 | 1133 | 21072 | 1410 | 1510 | 2990 |
| [T14](contexts/T14.md) | 2 | 1585 | 21524 | 1608 | 2281 | 2219 |
| [T15](contexts/T15.md) | 1 | 1177 | 21116 | 1483 | 1996 | 2504 |
| [T16](contexts/T16.md) | 1 | 1174 | 21113 | 1480 | 1993 | 2507 |
| [T17](contexts/T17.md) | 1 | 1238 | 21177 | 1514 | 2127 | 2373 |
| [T18](contexts/T18.md) | 1 | 1181 | 21120 | 1443 | 1643 | 2857 |
| [T19](contexts/T19.md) | 1 | 1387 | 21326 | 1630 | 1830 | 2670 |
| [T20](contexts/T20.md) | 1 | 1681 | 21620 | 1971 | 3029 | 1471 |
| [T21](contexts/T21.md) | 1 | 1341 | 21280 | 1655 | 2635 | 1865 |
| [T22](contexts/T22.md) | 1 | 1408 | 21347 | 1542 | 1842 | 2658 |
| [T23](contexts/T23.md) | 1 | 1212 | 21151 | 1467 | 1667 | 2833 |
| [T24](contexts/T24.md) | 2 | 1462 | 21401 | 1618 | 1818 | 2682 |
| [T25](contexts/T25.md) | 1 | 1591 | 21530 | 1821 | 3228 | 1272 |
| [T26](contexts/T26.md) | 1 | 1258 | 21197 | 1653 | 2751 | 1749 |
| [T27](contexts/T27.md) | 1 | 1260 | 21199 | 1599 | 2463 | 2037 |
| [T28](contexts/T28.md) | 1 | 1591 | 21530 | 1858 | 2329 | 2171 |
| [T29](contexts/T29.md) | 1 | 1487 | 21426 | 1778 | 2616 | 1884 |
| [T30](contexts/T30.md) | 1 | 1224 | 21163 | 1487 | 2192 | 2308 |
| [T31](contexts/T31.md) | 1 | 1310 | 21249 | 1544 | 2436 | 2064 |
| [T32](contexts/T32.md) | 1 | 1240 | 21179 | 1485 | 2190 | 2310 |
| [T33](contexts/T33.md) | 1 | 1305 | 21244 | 1493 | 2398 | 2102 |
| [T34](contexts/T34.md) | 1 | 1548 | 21487 | 1693 | 3317 | 1183 |
| [T35](contexts/T35.md) | 1 | 1201 | 21140 | 1390 | 1590 | 2910 |
| [T36](contexts/T36.md) | 1 | 1260 | 21199 | 1401 | 1701 | 2799 |
| [T37](contexts/T37.md) | 1 | 1179 | 21118 | 1379 | 1579 | 2921 |
| [T38](contexts/T38.md) | 1 | 1399 | 26311 | 1726 | 3023 | 1477 |
| [T39](contexts/T39.md) | 1 | 1522 | 26434 | 1764 | 2430 | 2070 |
| [T40](contexts/T40.md) | 1 | 1543 | 25939 | 1772 | 2965 | 1535 |
| [T41](contexts/T41.md) | 1 | 1488 | 25884 | 1617 | 2311 | 2189 |
| [T42](contexts/T42.md) | 3 | 1597 | 25993 | 1557 | 2637 | 1863 |
| [T43](contexts/T43.md) | 1 | 1370 | 25766 | 1613 | 2285 | 2215 |
| [T44](contexts/T44.md) | 2 | 1480 | 25876 | 1619 | 2875 | 1625 |
| [T45](contexts/T45.md) | 1 | 1337 | 26249 | 1551 | 2848 | 1652 |
| [T46](contexts/T46.md) | 1 | 1320 | 21259 | 1601 | 2798 | 1702 |
| [T47](contexts/T47.md) | 1 | 1355 | 21294 | 1516 | 2032 | 2468 |
| [T48](contexts/T48.md) | 1 | 1130 | 21069 | 1304 | 1604 | 2896 |
| [T49](contexts/T49.md) | 2 | 1549 | 26461 | 1710 | 3107 | 1393 |
| [T50](contexts/T50.md) | 1 | 1266 | 21205 | 1385 | 1685 | 2815 |
| [T51](contexts/T51.md) | 2 | 1328 | 21267 | 1459 | 2366 | 2134 |
| [T52](contexts/T52.md) | 1 | 1082 | 21021 | 1303 | 1623 | 2877 |
| [T53](contexts/T53.md) | 1 | 1391 | 26304 | 1478 | 1738 | 2762 |
| [T54](contexts/T54.md) | 1 | 1275 | 21214 | 1520 | 1780 | 2720 |
| [T55](contexts/T55.md) | 3 | 1413 | 25809 | 1586 | 2046 | 2454 |
| [T56](contexts/T56.md) | 2 | 1174 | 21113 | 1604 | 2112 | 2388 |
| [T57](contexts/T57.md) | 2 | 1056 | 25452 | 1493 | 2217 | 2283 |
| [T58](contexts/T58.md) | 2 | 1028 | 20967 | 1290 | 1470 | 3030 |
| [T59](contexts/T59.md) | 1 | 1550 | 21489 | 1971 | 2444 | 2056 |
| [T60](contexts/T60.md) | 1 | 1193 | 21132 | 1477 | 2164 | 2336 |
| [T61](contexts/T61.md) | 1 | 1133 | 26046 | 1688 | 2741 | 1759 |
| [T62](contexts/T62.md) | 1 | 1236 | 26149 | 1744 | 3122 | 1378 |
| [T63](contexts/T63.md) | 2 | 1483 | 26396 | 1783 | 2696 | 1804 |
| [T64](contexts/T64.md) | 2 | 1333 | 26246 | 1606 | 2703 | 1797 |
| [T65](contexts/T65.md) | 3 | 1845 | 26757 | 2095 | 3792 | 708 |
| [T66](contexts/T66.md) | 1 | 1355 | 26267 | 1854 | 2834 | 1666 |
| [T67](contexts/T67.md) | 1 | 1444 | 26356 | 1932 | 2912 | 1588 |
| [T68](contexts/T68.md) | 3 | 1171 | 26084 | 1673 | 1773 | 2727 |
| [T69](contexts/T69.md) | 1 | 1269 | 26181 | 1700 | 2000 | 2500 |
| [T70](contexts/T70.md) | 3 | 1108 | 13987 | 1037 | 2919 | 1581 |

## Weryfikacja artefaktów dokumentacji
Zweryfikowano70 manifestów zgodnie ze schema, hashe pakietów i selektory dokumentów. Przykład planned przechodzi schema; nie można go oznaczyć done bez danych. Syntetyczne testy transferu odrzucają: missing_required_check, stale_revision, wrong_artifact_hash, duplicate_artifact, not_run_as_done, missing_file, unaccepted_done, contract_version_mismatch, planned_promoted_to_done. To testy kontraktu przekazania na kontrolowanych danych; nie testy przyszłego programu ani dowód jego ukończenia.

[Protokół kontekstu](CONTEXT-PROTOCOL.md) · [kontrakt handoffu](HANDOFF-CONTRACT.md) · [mapa transferów](DATA-FLOW.md) · [surowe pomiary](context-audit.json).
