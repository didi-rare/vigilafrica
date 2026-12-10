# Equivalence after loading every country (task 4.3)

5829 of 16716 events changed label.

| changed events | category |
|---|---|
| 2675 | same country (Cameroon), state <null> -> named |
| 1044 | same country (Niger), state <null> -> named |
| 726 | same country (Benin), state <null> -> named |
| 330 | same country (Togo), state <null> -> named |
| 313 | Cote d'Ivoire renamed Côte d'Ivoire (the manifest's name; 000012 had the unaccented form) |
| 239 | same country (Chad), state <null> -> named |
| 229 | same country (Burkina Faso), state <null> -> named |
| 84 | <null> -> Central African Republic |
| 80 | same country (Ghana), state Northern East -> North East |
| 11 | Ghana -> Burkina Faso |
| 9 | Cameroon -> Nigeria |
| 8 | Nigeria -> <null> |
| 7 | Nigeria -> Cameroon |
| 6 | <null> -> Niger |
| 5 | Nigeria -> Niger |
| 5 | Cameroon -> Chad |
| 5 | <null> -> Burkina Faso |
| 5 | <null> -> Benin |
| 4 | Ghana -> Côte d'Ivoire |
| 4 | <null> -> Côte d'Ivoire |
| 4 | <null> -> Nigeria |
| 4 | Benin -> <null> |
| 4 | <null> -> Cameroon |
| 4 | Burkina Faso -> Togo |
| 4 | Niger -> Nigeria |
| 3 | Benin -> Niger |
| 3 | Nigeria -> Benin |
| 2 | Togo -> Ghana |
| 2 | <null> -> Ghana |
| 1 | Burkina Faso -> Côte d'Ivoire |
| 1 | Nigeria -> Chad |
| 1 | Togo -> Benin |
| 1 | Benin -> Nigeria |
| 1 | same country (Ghana), state Western North -> Western |
| 1 | Cameroon -> Central African Republic |
| 1 | same country (Ghana), state Ashanti -> Eastern |
| 1 | <null> -> Chad |
| 1 | Ghana -> Togo |
| 1 | Cameroon -> <null> |

## Every event whose country changed

`real` is an ingested EONET event, `probe` one of equivalence-probes.sql's. Touched units are every ADM1 (code:name:area) and ADM0 its geometry intersects after the load, smallest first; the trigger takes the smallest ADM1, else the smallest ADM0. No unit touched means the point is in no country's file.

| kind | source_id | type | lon, lat | before | after | ADM1 touched | ADM0 touched |
|---|---|---|---|---|---|---|---|
| real | EONET_26546 | Point | 2.3064, 11.7104 | <null> / <null> | Benin / Alibori | BJ:Alibori:26649km2 | BJ |
| real | EONET_26656 | Point | 2.1873, 11.5975 | <null> / <null> | Burkina Faso / Tapoa | BF:Tapoa:15367km2 | BF |
| real | EONET_26880 | Point | 2.6722, 12.3056 | Benin / <null> | Niger / Tillabéri | NE:Tillabéri:90202km2 | NE |
| probe | EQV_GH_-0.8_11 | Point | -0.8000, 11.0000 | <null> / <null> | Burkina Faso / Nazinon | BF:Nazinon:11612km2 | BF |
| probe | EQV_GH_-1.6_11 | Point | -1.6000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-1.7_11 | Point | -1.7000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-1.8_11 | Point | -1.8000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-1.9_11 | Point | -1.9000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-2.1_11 | Point | -2.1000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-2.2_11 | Point | -2.2000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-2.3_11 | Point | -2.3000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-2.4_11 | Point | -2.4000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-2.5_11 | Point | -2.5000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-2.6_11 | Point | -2.6000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-2.6_8.1 | Point | -2.6000, 8.1000 | Ghana / Bono | Côte d'Ivoire / Gontougo | CI:Gontougo:16136km2 | CI |
| probe | EQV_GH_-2.7_8 | Point | -2.7000, 8.0000 | Ghana / Bono | Côte d'Ivoire / Gontougo | CI:Gontougo:16136km2 | CI |
| probe | EQV_GH_-2.7_9.5 | Point | -2.7000, 9.5000 | <null> / <null> | Burkina Faso / Djoro | BF:Djoro:16529km2 | BF |
| probe | EQV_GH_-2.8_10.4 | Point | -2.8000, 10.4000 | <null> / <null> | Burkina Faso / Djoro | BF:Djoro:16529km2 | BF |
| probe | EQV_GH_-2.8_7.9 | Point | -2.8000, 7.9000 | Ghana / Bono | Côte d'Ivoire / Gontougo | CI:Gontougo:16136km2 | CI |
| probe | EQV_GH_-2_11 | Point | -2.0000, 11.0000 | Ghana / Upper West | Burkina Faso / Nando | BF:Nando:21709km2 | BF |
| probe | EQV_GH_-3.1_6.1 | Point | -3.1000, 6.1000 | <null> / <null> | Côte d'Ivoire / Sud-Comoe | CI:Sud-Comoe:7057km2 | CI |
| probe | EQV_GH_-3.1_9.8 | Point | -3.1000, 9.8000 | Burkina Faso / <null> | Côte d'Ivoire / Bounkani | CI:Bounkani:22097km2 | CI |
| probe | EQV_GH_-3.2_5.2 | Point | -3.2000, 5.2000 | <null> / <null> | Côte d'Ivoire / Sud-Comoe | CI:Sud-Comoe:7057km2 | CI |
| probe | EQV_GH_-3.2_5.3 | Point | -3.2000, 5.3000 | <null> / <null> | Côte d'Ivoire / Sud-Comoe | CI:Sud-Comoe:7057km2 | CI |
| probe | EQV_GH_-3.2_6.4 | Point | -3.2000, 6.4000 | Ghana / Western North | Côte d'Ivoire / Indenie-Djuablin | CI:Indenie-Djuablin:6968km2 | CI |
| probe | EQV_GH_-3.2_9.9 | Point | -3.2000, 9.9000 | <null> / <null> | Côte d'Ivoire / Bounkani | CI:Bounkani:22097km2 | CI |
| probe | EQV_GH_0.1_5.7 | Point | 0.1000, 5.7000 | <null> / <null> | Ghana / Greater Accra | GH:Greater Accra:3705km2 | GH |
| probe | EQV_GH_0.3_10.4 | Point | 0.3000, 10.4000 | Togo / <null> | Ghana / North East | GH:North East:9072km2 | GH |
| probe | EQV_GH_0.5_11 | Point | 0.5000, 11.0000 | Burkina Faso / <null> | Togo / Savanes | TG:Savanes:8479km2 | TG |
| probe | EQV_GH_0.6_8 | Point | 0.6000, 8.0000 | Ghana / Oti | Togo / Centrale | TG:Centrale:13137km2 | TG |
| probe | EQV_GH_0.7_11 | Point | 0.7000, 11.0000 | Burkina Faso / <null> | Togo / Savanes | TG:Savanes:8479km2 | TG |
| probe | EQV_GH_0.7_8.4 | Point | 0.7000, 8.4000 | Togo / <null> | Ghana / Oti | GH:Oti:11032km2 | GH |
| probe | EQV_GH_0.8_10.7 | Point | 0.8000, 10.7000 | Togo / <null> | Benin / Atacora | BJ:Atacora:20580km2 | BJ |
| probe | EQV_GH_0.8_11 | Point | 0.8000, 11.0000 | Burkina Faso / <null> | Togo / Savanes | TG:Savanes:8479km2 | TG |
| probe | EQV_GH_0.9_10.3 | Point | 0.9000, 10.3000 | <null> / <null> | Benin / Atacora | BJ:Atacora:20580km2 | BJ |
| probe | EQV_GH_0.9_11 | Point | 0.9000, 11.0000 | Burkina Faso / <null> | Togo / Savanes | TG:Savanes:8479km2 | TG |
| probe | EQV_GH_0_11.1 | Point | 0.0000, 11.1000 | <null> / <null> | Ghana / Upper East | GH:Upper East:8620km2 | GH |
| probe | EQV_NG_10.4_13.3 | Point | 10.4000, 13.3000 | <null> / <null> | Niger / Zinder | NE:Zinder:146662km2 | NE |
| probe | EQV_NG_10.4_6.9 | Point | 10.4000, 6.9000 | Cameroon / <null> | Nigeria / Taraba | NG:Taraba:58814km2 | NG |
| probe | EQV_NG_10.5_13.3 | Point | 10.5000, 13.3000 | <null> / <null> | Niger / Zinder | NE:Zinder:146662km2 | NE |
| probe | EQV_NG_11.7_13.3 | Point | 11.7000, 13.3000 | <null> / <null> | Niger / Diffa | NE:Diffa:145744km2 | NE |
| probe | EQV_NG_11.9_7.4 | Point | 11.9000, 7.4000 | Cameroon / <null> | Nigeria / Adamawa | NG:Adamawa:37965km2 | NG |
| probe | EQV_NG_12.1_13.1 | Point | 12.1000, 13.1000 | Nigeria / Yobe | Niger / Diffa | NE:Diffa:145744km2 | NE |
| probe | EQV_NG_12.2_8.1 | Point | 12.2000, 8.1000 | Nigeria / Adamawa | Cameroon / Adamaoua | CM:Adamaoua:63986km2 | CM |
| probe | EQV_NG_12.4_8.5 | Point | 12.4000, 8.5000 | Nigeria / Adamawa | Cameroon / Nord | CM:Nord:66186km2 | CM |
| probe | EQV_NG_12.6_8.6 | Point | 12.6000, 8.6000 | Cameroon / <null> | Nigeria / Adamawa | NG:Adamawa:37965km2 | NG |
| probe | EQV_NG_12.8_13.4 | Point | 12.8000, 13.4000 | Niger / <null> | Nigeria / Borno | NG:Borno:72340km2 | NG |
| probe | EQV_NG_12.8_8.9 | Point | 12.8000, 8.9000 | Cameroon / <null> | Nigeria / Adamawa | NG:Adamawa:37965km2 | NG |
| probe | EQV_NG_12.9_9.1 | Point | 12.9000, 9.1000 | <null> / <null> | Cameroon / Nord | CM:Nord:66186km2 | CM |
| probe | EQV_NG_12.9_9.4 | Point | 12.9000, 9.4000 | <null> / <null> | Nigeria / Adamawa | NG:Adamawa:37965km2 | NG |
| probe | EQV_NG_13.6_10.7 | Point | 13.6000, 10.7000 | Cameroon / <null> | Nigeria / Adamawa | NG:Adamawa:37965km2 | NG |
| probe | EQV_NG_13.7_10.9 | Point | 13.7000, 10.9000 | Cameroon / <null> | Nigeria / Adamawa | NG:Adamawa:37965km2 | NG |
| probe | EQV_NG_14.1_9.8 | Point | 14.1000, 9.8000 | <null> / <null> | Chad / Mayo Kebbi Ouest | TD:Mayo Kebbi Ouest:12526km2 | TD |
| probe | EQV_NG_14.3_10 | Point | 14.3000, 10.0000 | Cameroon / <null> | Chad / Mayo Kebbi Ouest | TD:Mayo Kebbi Ouest:12526km2 | TD |
| probe | EQV_NG_14.4_10 | Point | 14.4000, 10.0000 | Cameroon / <null> | Chad / Mayo Kebbi Ouest | TD:Mayo Kebbi Ouest:12526km2 | TD |
| probe | EQV_NG_14.4_11.4 | Point | 14.4000, 11.4000 | Nigeria / Borno | Cameroon / Extrême-Nord | CM:Extrême-Nord:34031km2 | CM |
| probe | EQV_NG_14.5_10 | Point | 14.5000, 10.0000 | <null> / <null> | Cameroon / Extrême-Nord | CM:Extrême-Nord:34031km2 | CM |
| probe | EQV_NG_14.5_6 | Point | 14.5000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.5_6.1 | Point | 14.5000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.6_11.5 | Point | 14.6000, 11.5000 | Cameroon / <null> | Nigeria / Borno | NG:Borno:72340km2 | NG |
| probe | EQV_NG_14.6_11.7 | Point | 14.6000, 11.7000 | Cameroon / <null> | Nigeria / Borno | NG:Borno:72340km2 | NG |
| probe | EQV_NG_14.6_5.3 | Point | 14.6000, 5.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.6_5.4 | Point | 14.6000, 5.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.6_5.6 | Point | 14.6000, 5.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.6_6 | Point | 14.6000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.6_6.1 | Point | 14.6000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.6_6.2 | Point | 14.6000, 6.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_4.9 | Point | 14.7000, 4.9000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_14.7_5 | Point | 14.7000, 5.0000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_14.7_5.1 | Point | 14.7000, 5.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_5.2 | Point | 14.7000, 5.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_5.3 | Point | 14.7000, 5.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_5.4 | Point | 14.7000, 5.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_5.5 | Point | 14.7000, 5.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_5.6 | Point | 14.7000, 5.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_5.7 | Point | 14.7000, 5.7000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_5.8 | Point | 14.7000, 5.8000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_5.9 | Point | 14.7000, 5.9000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_6 | Point | 14.7000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_6.1 | Point | 14.7000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_6.2 | Point | 14.7000, 6.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.7_8.9 | Point | 14.7000, 8.9000 | <null> / <null> | Cameroon / Nord | CM:Nord:66186km2 | CM |
| probe | EQV_NG_14.8_4.6 | Point | 14.8000, 4.6000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13762km2 | CF |
| probe | EQV_NG_14.8_4.7 | Point | 14.8000, 4.7000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13762km2 | CF |
| probe | EQV_NG_14.8_4.8 | Point | 14.8000, 4.8000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_14.8_4.9 | Point | 14.8000, 4.9000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_14.8_5 | Point | 14.8000, 5.0000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_14.8_5.1 | Point | 14.8000, 5.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_5.2 | Point | 14.8000, 5.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_5.3 | Point | 14.8000, 5.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_5.4 | Point | 14.8000, 5.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_5.5 | Point | 14.8000, 5.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_5.6 | Point | 14.8000, 5.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_5.7 | Point | 14.8000, 5.7000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_5.8 | Point | 14.8000, 5.8000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_5.9 | Point | 14.8000, 5.9000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_6 | Point | 14.8000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_6.1 | Point | 14.8000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_6.2 | Point | 14.8000, 6.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.8_6.3 | Point | 14.8000, 6.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_12.2 | Point | 14.9000, 12.2000 | Cameroon / <null> | Chad / Hadjer Lamis | TD:Hadjer Lamis:30678km2 | TD |
| probe | EQV_NG_14.9_12.3 | Point | 14.9000, 12.3000 | Cameroon / <null> | Chad / Hadjer Lamis | TD:Hadjer Lamis:30678km2 | TD |
| probe | EQV_NG_14.9_4.5 | Point | 14.9000, 4.5000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13762km2 | CF |
| probe | EQV_NG_14.9_4.6 | Point | 14.9000, 4.6000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13762km2 | CF |
| probe | EQV_NG_14.9_4.7 | Point | 14.9000, 4.7000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_14.9_4.8 | Point | 14.9000, 4.8000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_14.9_4.9 | Point | 14.9000, 4.9000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_14.9_5 | Point | 14.9000, 5.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_5.1 | Point | 14.9000, 5.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_5.2 | Point | 14.9000, 5.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_5.3 | Point | 14.9000, 5.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_5.4 | Point | 14.9000, 5.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_5.5 | Point | 14.9000, 5.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_5.6 | Point | 14.9000, 5.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_5.7 | Point | 14.9000, 5.7000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_5.8 | Point | 14.9000, 5.8000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_5.9 | Point | 14.9000, 5.9000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_6 | Point | 14.9000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_6.1 | Point | 14.9000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_6.2 | Point | 14.9000, 6.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_6.3 | Point | 14.9000, 6.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_6.4 | Point | 14.9000, 6.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_6.5 | Point | 14.9000, 6.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_6.6 | Point | 14.9000, 6.6000 | Cameroon / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_14.9_8.8 | Point | 14.9000, 8.8000 | <null> / <null> | Cameroon / Nord | CM:Nord:66186km2 | CM |
| probe | EQV_NG_15_4.5 | Point | 15.0000, 4.5000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13762km2 | CF |
| probe | EQV_NG_15_4.6 | Point | 15.0000, 4.6000 | <null> / <null> | Central African Republic / Mambéré-Kadéï | CF:Mambéré-Kadéï:13762km2 | CF |
| probe | EQV_NG_15_4.7 | Point | 15.0000, 4.7000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_15_4.8 | Point | 15.0000, 4.8000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_15_4.9 | Point | 15.0000, 4.9000 | <null> / <null> | Central African Republic / Mambéré | CF:Mambéré:15751km2 | CF |
| probe | EQV_NG_15_5 | Point | 15.0000, 5.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_5.1 | Point | 15.0000, 5.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_5.2 | Point | 15.0000, 5.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_5.3 | Point | 15.0000, 5.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_5.4 | Point | 15.0000, 5.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_5.5 | Point | 15.0000, 5.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_5.6 | Point | 15.0000, 5.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_5.7 | Point | 15.0000, 5.7000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_5.8 | Point | 15.0000, 5.8000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_5.9 | Point | 15.0000, 5.9000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_6 | Point | 15.0000, 6.0000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_6.1 | Point | 15.0000, 6.1000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_6.2 | Point | 15.0000, 6.2000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_6.3 | Point | 15.0000, 6.3000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_6.4 | Point | 15.0000, 6.4000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_6.5 | Point | 15.0000, 6.5000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_6.6 | Point | 15.0000, 6.6000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_15_6.7 | Point | 15.0000, 6.7000 | <null> / <null> | Central African Republic / Nana-Mambéré | CF:Nana-Mambéré:27289km2 | CF |
| probe | EQV_NG_2.1_6.3 | Point | 2.1000, 6.3000 | Benin / <null> | <null> / <null> | - | - |
| probe | EQV_NG_2.2_11.6 | Point | 2.2000, 11.6000 | <null> / <null> | Burkina Faso / Tapoa | BF:Tapoa:15367km2 | BF |
| probe | EQV_NG_2.2_6.3 | Point | 2.2000, 6.3000 | Benin / <null> | <null> / <null> | - | - |
| probe | EQV_NG_2.4_11.8 | Point | 2.4000, 11.8000 | <null> / <null> | Benin / Alibori | BJ:Alibori:26649km2 | BJ |
| probe | EQV_NG_2.4_12.1 | Point | 2.4000, 12.1000 | <null> / <null> | Niger / Tillabéri | NE:Tillabéri:90202km2 | NE |
| probe | EQV_NG_2.7_12.3 | Point | 2.7000, 12.3000 | Benin / <null> | Niger / Tillabéri | NE:Tillabéri:90202km2 | NE |
| probe | EQV_NG_2.8_12.4 | Point | 2.8000, 12.4000 | Benin / <null> | Niger / Tillabéri | NE:Tillabéri:90202km2 | NE |
| probe | EQV_NG_2_6.3 | Point | 2.0000, 6.3000 | Benin / <null> | <null> / <null> | - | - |
| probe | EQV_NG_3.5_11.3 | Point | 3.5000, 11.3000 | Nigeria / Kebbi | Benin / Alibori | BJ:Alibori:26649km2 | BJ |
| probe | EQV_NG_3.5_11.5 | Point | 3.5000, 11.5000 | Benin / <null> | Nigeria / Kebbi | NG:Kebbi:36274km2 | NG |
| probe | EQV_NG_3.6_11.2 | Point | 3.6000, 11.2000 | Nigeria / Kebbi | Benin / Alibori | BJ:Alibori:26649km2 | BJ |
| probe | EQV_NG_3.7_11.1 | Point | 3.7000, 11.1000 | <null> / <null> | Benin / Alibori | BJ:Alibori:26649km2 | BJ |
| probe | EQV_NG_3.8_10.7 | Point | 3.8000, 10.7000 | <null> / <null> | Benin / Alibori | BJ:Alibori:26649km2 | BJ |
| probe | EQV_NG_4.1_13 | Point | 4.1000, 13.0000 | Nigeria / Kebbi | Niger / Dosso | NE:Dosso:31611km2 | NE |
| probe | EQV_NG_4.5_13.7 | Point | 4.5000, 13.7000 | Nigeria / Sokoto | Niger / Dosso | NE:Dosso:31611km2 | NE |
| probe | EQV_NG_5.1_5.7 | Point | 5.1000, 5.7000 | <null> / <null> | Nigeria / Delta | NG:Delta:16999km2 | NG |
| probe | EQV_NG_5.2_5.6 | Point | 5.2000, 5.6000 | Nigeria / Delta | <null> / <null> | - | - |
| probe | EQV_NG_5.3_5.6 | Point | 5.3000, 5.6000 | Nigeria / Delta | <null> / <null> | - | - |
| probe | EQV_NG_5.5_5.4 | Point | 5.5000, 5.4000 | Nigeria / Delta | <null> / <null> | - | - |
| probe | EQV_NG_5.8_13.8 | Point | 5.8000, 13.8000 | Niger / <null> | Nigeria / Sokoto | NG:Sokoto:32239km2 | NG |
| probe | EQV_NG_6.1_13.7 | Point | 6.1000, 13.7000 | Niger / <null> | Nigeria / Sokoto | NG:Sokoto:32239km2 | NG |
| probe | EQV_NG_6.2_13.7 | Point | 6.2000, 13.7000 | Niger / <null> | Nigeria / Sokoto | NG:Sokoto:32239km2 | NG |
| probe | EQV_NG_6.7_4.4 | Point | 6.7000, 4.4000 | Nigeria / Rivers | <null> / <null> | - | - |
| probe | EQV_NG_6.7_4.5 | Point | 6.7000, 4.5000 | Nigeria / Rivers | <null> / <null> | - | - |
| probe | EQV_NG_7.2_13.1 | Point | 7.2000, 13.1000 | Nigeria / Katsina | Niger / Maradi | NE:Maradi:39261km2 | NE |
| probe | EQV_NG_7.2_4.5 | Point | 7.2000, 4.5000 | Nigeria / Rivers | <null> / <null> | - | - |
| probe | EQV_NG_7.4_13.1 | Point | 7.4000, 13.1000 | <null> / <null> | Nigeria / Katsina | NG:Katsina:24005km2 | NG |
| probe | EQV_NG_7.7_4.5 | Point | 7.7000, 4.5000 | <null> / <null> | Nigeria / Akwa Ibom | NG:Akwa Ibom:6785km2 | NG |
| probe | EQV_NG_7_4.5 | Point | 7.0000, 4.5000 | Nigeria / Rivers | <null> / <null> | - | - |
| probe | EQV_NG_8.1_13.3 | Point | 8.1000, 13.3000 | <null> / <null> | Niger / Maradi | NE:Maradi:39261km2 | NE |
| probe | EQV_NG_8.3_4.8 | Point | 8.3000, 4.8000 | Nigeria / Cross River | <null> / <null> | - | - |
| probe | EQV_NG_8.7_4.6 | Point | 8.7000, 4.6000 | Cameroon / <null> | <null> / <null> | - | - |
| probe | EQV_NG_8.8_12.9 | Point | 8.8000, 12.9000 | <null> / <null> | Niger / Zinder | NE:Zinder:146662km2 | NE |
| probe | EQV_NG_8.9_5.6 | Point | 8.9000, 5.6000 | Cameroon / <null> | Nigeria / Cross River | NG:Cross River:20990km2 | NG |
| probe | EQV_NG_9.3_6.2 | Point | 9.3000, 6.2000 | Nigeria / Cross River | Cameroon / Sud-Ouest | CM:Sud-Ouest:24775km2 | CM |
| probe | EQV_NG_9.9_6.8 | Point | 9.9000, 6.8000 | Nigeria / Taraba | Cameroon / Nord-Ouest | CM:Nord-Ouest:17327km2 | CM |
| probe | EQV_POLY_10.0_7.0 | Polygon | 10.1500, 7.1500 | Nigeria / Taraba | Cameroon / Nord-Ouest | CM:Nord-Ouest:17327km2 NG:Taraba:58814km2 | CM NG |
| probe | EQV_POLY_14.0_10.0 | Polygon | 14.1500, 10.1500 | Cameroon / <null> | Chad / Mayo Kebbi Ouest | TD:Mayo Kebbi Ouest:12526km2 CM:Extrême-Nord:34031km2 CM:Nord:66186km2 | CM TD |
| probe | EQV_POLY_14.0_11.0 | Polygon | 14.1500, 11.1500 | Nigeria / Borno | Cameroon / Extrême-Nord | CM:Extrême-Nord:34031km2 NG:Borno:72340km2 | CM NG |
| probe | EQV_POLY_14.0_13.0 | Polygon | 14.1500, 13.1500 | Nigeria / Borno | Chad / Lac | TD:Lac:19852km2 CM:Extrême-Nord:34031km2 NG:Borno:72340km2 | CM NG TD |
| probe | EQV_POLY_2.0_6.0 | Polygon | 2.1500, 6.1500 | Benin / <null> | <null> / <null> | - | - |
| probe | EQV_POLY_3.0_9.0 | Polygon | 3.1500, 9.1500 | Nigeria / Kwara | Benin / Borgou | BJ:Borgou:25746km2 NG:Kwara:33644km2 | BJ NG |
| probe | EQV_POLY_4.0_13.0 | Polygon | 4.1500, 13.1500 | Nigeria / Sokoto | Niger / Dosso | NE:Dosso:31611km2 NG:Sokoto:32239km2 NG:Kebbi:36274km2 | NG NE |

## Events that lost their country: distance to the nearest country outlines

From lost-country.tsv (run.sh). The distances are measured; whether a point is on land or water is **not** (there is no land mask in this bench), so any land/water reading of these rows is unverified.

| source_id | lon, lat | nearest outlines |
|---|---|---|
| EQV_NG_2.1_6.3 | 2.1000, 6.3000 | BJ 2699m, TG 32502m, NG 67940m |
| EQV_NG_2.2_6.3 | 2.2000, 6.3000 | BJ 4197m, TG 43556m, NG 56975m |
| EQV_NG_2_6.3 | 2.0000, 6.3000 | BJ 742m, TG 21461m, NG 78932m |
| EQV_NG_5.2_5.6 | 5.2000, 5.6000 | NG 193m, BJ 288776m, CM 380550m |
| EQV_NG_5.3_5.6 | 5.3000, 5.6000 | NG 412m, BJ 299366m, CM 369815m |
| EQV_NG_5.5_5.4 | 5.5000, 5.4000 | NG 838m, BJ 327305m, CM 343175m |
| EQV_NG_6.7_4.4 | 6.7000, 4.4000 | NG 1232m, CM 200379m, GQ 220424m |
| EQV_NG_6.7_4.5 | 6.7000, 4.5000 | NG 1094m, CM 199737m, GQ 225943m |
| EQV_NG_7.2_4.5 | 7.2000, 4.5000 | NG 474m, CM 144285m, GQ 180592m |
| EQV_NG_7_4.5 | 7.0000, 4.5000 | NG 2062m, CM 166463m, GQ 198225m |
| EQV_NG_8.3_4.8 | 8.3000, 4.8000 | NG 1773m, CM 25698m, GQ 120949m |
| EQV_NG_8.7_4.6 | 8.7000, 4.6000 | CM 183m, NG 22389m, GQ 89779m |
| EQV_POLY_2.0_6.0 | 2.1500, 6.1500 | BJ 742m, TG 21391m, NG 46059m |
