# position-ingest: recepção de posições de veículos em alto volume

> Aprovado pelo Murilo em 23/12/2026. Etapa 1 concluída no mesmo dia: a meta de vazão foi confirmada
> em execuções curtas (ver "O que a etapa 1 mostrou").

## O problema

50 mil veículos mandam a posição a cada 5 segundos: 10 mil posições por segundo. O sistema precisa
guardar por onde cada um passou e responder onde está agora, sem ficar para trás, sem estourar a
memória e sem perder o que já confirmou.

## O que o projeto quer provar

1. **Para que serve a fila.** O mesmo sistema com e sem RabbitMQ, com o MongoDB parado por 60 segundos.
2. **Onde está o limite.** Até quanto esta máquina aguenta e qual peça trava primeiro.
3. **Quanto demora para se recuperar.** O tempo para zerar o atraso depois de uma parada.
4. **Uma melhoria em Go com antes e depois**, encontrada com o perfil de execução (`pprof`).

Repetidos, fila de erro e processo derrubado sob carga são requisito, não manchete: o
[`charge-service`](https://github.com/zushw/charge-service) já mostra isso.

## Escopo

**Entra**

- Recebedor em Go: recebe pacotes com uma ou várias posições por HTTP.
- RabbitMQ: uma fila com tamanho máximo e uma fila de erro.
- Processador em Go: vários trabalhadores em paralelo, gravando em lotes.
- MongoDB: histórico e última posição.
- Duas consultas: última posição e trajeto de um veículo num período.
- Gerador de carga, medições e gráficos.

**Fica de fora**

- Mapa, telas, login, rotas, previsão de chegada e cercas virtuais.
- Kubernetes e nuvem.
- Várias cópias do RabbitMQ ou do MongoDB. A divisão do banco entre máquinas é explicada, não demonstrada.
- Código, nomes ou dados de qualquer trabalho do Murilo. Tudo é simulado.

## Arquitetura

```
Gerador de carga (dentro da rede do Docker)
      │ HTTP
      ▼
Recebedor ──► RabbitMQ ──► Processador ──► MongoDB
                  │                         histórico
                  └─► fila de erro          última posição
```

Cada passo só confirma depois que o seguinte confirmou. O celular ouve "ok" quando a fila guardou; a
fila apaga quando o MongoDB gravou.

## Decisões

| Decisão | Motivo | Custo |
|---|---|---|
| A ordem de chegada não importa | O histórico não depende dela, e a última posição só muda se a nova for mais recente. Permite vários trabalhadores numa fila só | Um cálculo que dependa da sequência exigiria outro desenho |
| Repetido é reconhecido por veículo + horário do aparelho | Índice único no MongoDB; repetido conta como já gravado | O índice cresce com o histórico |
| Horário mais de 2 minutos no futuro é recusado | Um relógio adiantado congelaria a última posição | Aparelho com relógio errado perde dados até se corrigir |
| Fila com no máximo 1 milhão de mensagens; cheia, o recebedor responde "tente mais tarde" | A memória fica limitada. São cerca de 100 segundos de folga a 10 mil mensagens por segundo | O aparelho precisa guardar e reenviar, com espera variável |
| MongoDB fora do ar: o processador pausa | Falhar e devolver esgotaria as [20 entregas](https://www.rabbitmq.com/docs/quorum-queues) e tiraria posições boas da fila | O atraso cresce durante a pausa |
| Só mensagem estragada vai para a fila de erro | Ela não trava as outras | Alguém precisa olhar essa fila |
| Memória do RabbitMQ e do MongoDB fixada | Os padrões somados não cabem nos 4 GB do Docker ([RabbitMQ](https://www.rabbitmq.com/docs/quorum-queues), [MongoDB](https://www.mongodb.com/docs/manual/core/wiredtiger/)) | Teto de vazão menor |

**Divisão inicial da memória do Docker (4 GB):** RabbitMQ 768 MB, MongoDB 1,5 GB, recebedor 256 MB,
processador 256 MB, medições 384 MB. Total: cerca de 3,2 GB.

**Como guardar o histórico** será decidido com medida:

1. Um registro por posição: ponto de partida, porque barra repetidos sozinho.
2. Um registro por pacote: menos registros e índice menor, mas o reenvio precisa repetir o mesmo pacote.
3. A coleção do MongoDB para dados no tempo, que
   [não aceita índice único](https://www.mongodb.com/docs/manual/core/timeseries/timeseries-limitations/).

## Por que não Kafka

O Kafka é comum neste domínio: o [Uber](https://www.uber.com/en-NL/blog/ubers-emergency-button-and-the-technologies-behind-it)
descreve posições passando por ele. O RabbitMQ serve aqui porque cada posição é processada uma vez, por
um só tipo de consumidor, e ninguém relê a fila. Eu trocaria se fosse preciso reprocessar o passado, se
vários sistemas lessem os mesmos dados ou se o atraso normal passasse de
[5 milhões de mensagens](https://www.rabbitmq.com/docs/quorum-queues).

## Metas

| O quê | Meta inicial | Como se mede |
|---|---|---|
| Vazão | 10 mil posições por segundo por 10 minutos, uma por pacote | Publicar também mensagens por segundo e posições por pacote |
| Tempo do recebimento à gravação | 99% abaixo de 1 segundo | Os dois horários vêm do mesmo relógio, dentro do Docker |
| Memória | Até 256 MB por serviço em Go | Limite imposto pelo Docker, sem o serviço ser encerrado |
| Processador derrubado sob carga | Nenhuma posição confirmada falta no banco | Comparar o que o gerador teve confirmado com o que foi gravado |
| MongoDB parado por 60 segundos | Nenhum envio recusado; atraso zerado depois | Comparar com a versão sem fila |
| MongoDB parado além da folga | Envios recusados, memória estável | Memória e tamanho da fila durante a parada |
| Repetidos e embaralhados | Mesmo resultado final que na ordem certa | Teste automático |
| Concorrência | Nenhum aviso do detector de corridas do Go | Em toda execução dos testes |
| Tamanho do lote | Escolhido por medida | Lotes de 1, 100 e 1.000 |

**Regras da medição**

- O gerador manda num [ritmo fixo](https://grafana.com/docs/k6/latest/using-k6/scenarios/concepts/open-vs-closed/),
  mesmo se o sistema ficar lento, e antes é testado sozinho para provar que não é ele o limite.
- O banco começa cheio: vazio, parece mais rápido do que é.
- Três execuções por cenário, publicando a do meio.
- O README diz a máquina (12 núcleos lógicos, 32 GB; Docker com 4 núcleos e 4 GB) e que o gerador
  disputa recursos com o sistema.

## O que a etapa 1 mostrou

Medições de 10 a 15 segundos, com o banco quase vazio e dados simulados. Servem para escolher a meta, não para o
README final. Foram refeitas depois da revisão, com o gerador corrigido.

| Carga pedida | Entregue | Do recebimento à gravação (99%) |
|---|---|---|
| 10 mil posições por segundo, uma por pacote (3 vezes) | 9.969 a 9.978 por segundo | 212 a 331 ms |
| 15 mil posições por segundo, uma por pacote | 13.786 por segundo: passou do limite | 646 ms |
| 40 mil posições por segundo, cinco por pacote | cerca de 39.750 por segundo | 517 ms |
| 60 mil posições por segundo, cinco por pacote | cerca de 54.500 por segundo: passou do limite | 1 s |

- Nenhuma posição confirmada faltou no banco, conferindo uma por uma.
- **A meta fica em 10 mil por segundo.** O teto está perto de 14 mil pacotes por segundo: a folga é pequena.
- **Pacote pesa mais que posição.** Com cinco posições por pacote, o teto em posições é quase quatro vezes maior.
- **O processador não é o gargalo.** Ele termina quase junto com o último envio. Falta descobrir o que limita a
  entrada na fila.
- **O gerador passou para dentro do Docker.** A passagem de rede do Windows derrubava conexões antes de o sistema
  chegar ao limite. O custo é ele disputar os 4 núcleos com o sistema.
- **O número de conexões muda o resultado.** Cada envio espera a fila confirmar; com 256 conexões, o teste media as
  conexões, não o sistema. Agora são 2.048.

## Limites que o README vai admitir

- "Nada se perde" vale para programa derrubado, não para perda da máquina ou do disco.
- A esse ritmo seriam 864 milhões de posições por dia, cerca de 130 GB se cada uma ocupar 150 bytes.
  O projeto mede minutos, não dias.
- Veículos, trajetos e falhas são simulados.

## Etapas

| Etapa | Pronta quando |
|---|---|
| 1. Teste curto | Uma posição atravessa tudo, e uma primeira medição confirma ou troca a meta de vazão |
| 2. Correção | Repetidos, embaralhados, fila de erro, pausa e desligamento sem perda têm teste |
| 3. Medição | Gerador confiável, gráficos e comparação do tamanho do lote. **Já é apresentável** |
| 4. Experimentos | Com e sem fila, limite da máquina, recuperação e forma do histórico |
| 5. Otimização e README | Antes e depois com `pprof`, e o README final |

Se o prazo apertar, corta-se primeiro a comparação das formas do histórico. A comparação com e sem fila
fica.

## Combinado

| Assunto | Decisão |
|---|---|
| Nome | `position-ingest` |
| Prazo | Teto de 4 semanas, com a etapa 3 pronta na metade |
| Ambiente | Só Docker Compose; Kubernetes já está no `charge-service` |
| Idioma do README | Inglês, como no `charge-service` |

## Pendente

- Tornar público o repositório no GitHub, só com o sim do Murilo. Ele foi criado privado em 24/12/2026.
