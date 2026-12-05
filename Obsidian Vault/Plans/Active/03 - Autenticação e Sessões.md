---
title: "03 - Autenticação e Sessões"
section: Plans
subsection: Active
type: implementation-plan
status: planned
date: 2026-09-07
tags: [versum, plans, api, go, auth, security, sessions]
up: "[[Plans/Active/_Index|Planos Ativos]]"
prev: "[[Plans/Active/_Index|Planos Ativos]]"
next: "[[Plans/Archive/_Index|Arquivo]]"
related: ["[[Docs/Architecture/Autenticação e Sessões]]", "[[Docs/Architecture/Privacidade e Consentimento]]", "[[Docs/Decisions/003 - Outbox para Magic Links]]", "[[Rules/02 - Segurança]]", "[[Plans/Archive/02 - Catálogo Bíblico]]", "[[Plans/Active/04 - Privacidade e Consentimento]]"]
---

# Autenticação e Sessões

> Atualização técnica em 2026-12-05: a API Go tem login por magic link, sessões web, seed de termos e operações de conta. O worker exige a URL de confirmação da troca de e-mail e executa a limpeza na partida e a cada hora. As tarefas restantes são a integração dos clientes, a validação de entrega real e a operação da rotação de chaves. Os checklists abaixo registram o planejamento original. Veja [o estado técnico atual](../../../api/docs/auth-known-limitations.md).

## Objetivo

Implementar a identidade do MVP sem senha: a pessoa solicita um magic link,
consome o token uma única vez e passa a ter sessões revogáveis por dispositivo.
O catálogo continua público. Progresso sincronizado, push e operações pessoais
exigem sessão válida; baixar conteúdo público não implica, por si só, coleta
sensível. O cliente Android e seu contrato de download ficam em plano próprio.

## Decisões do MVP

- O e-mail é a identidade da pessoa. O endereço é normalizado antes de ser
  persistido, cifrado em repouso e não é exposto em respostas públicas.
- Dados pessoais devem ser cifrados em repouso, inclusive em réplicas e
  backups. A chave não fica no banco nem no repositório; seu armazenamento,
  rotação e acesso ficam sob um serviço de gestão de chaves configurado por
  ambiente.
- Para localizar uma identidade sem descriptografar a tabela inteira, manter
  um índice cego separado: HMAC versionado do e-mail normalizado. O HMAC não
  substitui o valor cifrado nem pode ser usado para reconstruir o endereço.
- O token do magic link é aleatório, curto e de uso único. O banco armazena
  apenas seu hash, com expiração e consumo atômico.
- O endpoint de solicitação responde de forma indistinguível para e-mails
  existentes e inexistentes, evitando enumeração de contas.
- A sessão tem identidade própria, pertence a um dispositivo e pode ser
  revogada individualmente ou em conjunto.
- No web, a sessão usa cookie `httpOnly`, `Secure` em produção e política
  `SameSite` definida pelo fluxo. O Android trocará o link por uma sessão
  revogável em etapa própria do cliente.
- Tokens, cookies, e-mails e URLs de autenticação nunca entram em logs.
- O envio de e-mail fica atrás de uma porta; o primeiro adapter pode ser um
  transportador local para desenvolvimento e um provedor configurável para
  produção.
- Token, evento de entrega e transições de sessão que exigem consistência são
  coordenados por uma unidade de trabalho específica de identidade. A entrega
  de magic link usa outbox transacional conforme a
  [[Docs/Decisions/003 - Outbox para Magic Links|ADR 003]].

## Estado atual e checklist de execução

### Base já estabelecida

- [x] Value object `domain.Email` com validação e normalização.
- [x] Entidade `User` desacoplada de ciphertext, HMAC e versões de chave.
- [x] Portas de repositório por agregado no catálogo e em identidade.
- [x] Repositórios PostgreSQL e testes de integração para usuário, sessão e
  login token.
- [x] ADR e plano de segurança para a outbox.
- [x] Base temporal: porta `Clock`, `SystemClock` em UTC, TTL configurável e
  `RequestMagicLink` testado com relógio fixo.

### Retrato da branch em 2026-10-01

`feat/auth` implementa solicitação de magic link, proteção de e-mail, hashes,
limitação por Redis e publicação transacional do evento. O payload atual da
outbox contém apenas `user_id`/`login_token_id`: o token bruto é descartado,
logo o worker ainda não consegue construir o link. Entrega, consumo HTTP e
ciclo de sessão estão pendentes. O teste local de consumo referencia
`NewConsumeMagicLink`, ainda inexistente, e impede `go test ./...`.

Os itens abaixo descrevem o alvo. Parâmetros de retry/retenção definidos no
domínio não comprovam worker ou purge operacionais. A unidade de trabalho já
está implementada; a entrega completa ainda precisa ser concluída.

### Próxima sequência — nesta ordem

- [x] **Fixar políticas antes do schema:** decidir criação automática versus
  conta preexistente, invalidação de tokens anteriores, TTL, limite de retries,
  retenção e comportamento quando o e-mail falha.
- [ ] **Fechar as portas criptográficas:** usar `crypto/rand` para token e
  segredo de sessão; definir hash/HMAC, versionamento, proteção do payload de
  entrega e origem das chaves fora do banco.
- [x] **Criar migration da outbox:** id, tipo, `payload_ciphertext`, versão da
  chave, tentativas, `available_at`, lease, processamento, erro redigido e
  índices para eventos prontos.
- [x] **Implementar `IdentityAccessUnitOfWork`:** iniciar `pgx.Tx` e expor os
  repositórios de usuário, token e outbox vinculados à mesma transação.
- [ ] **Concluir `RequestMagicLink`:** gerar token, persistir somente hash,
  cifrar o segredo de entrega e gravar o evento na mesma transação. A resposta
  HTTP é sempre neutra.
- [ ] **Implementar consumidor da outbox no processo da API:** iniciar uma
  goroutine supervisionada no bootstrap para reivindicar uma pequena leva de
  eventos, confirmar a lease, enviar fora da transação e depois marcar sucesso
  ou reagendar retry. Extrair para processo dedicado somente com necessidade
  operacional comprovada.
- [ ] **Concluir `ConsumeMagicLink`:** consumo condicional e atômico, criação de
  sessão na mesma transação e limpeza/expiração do segredo de entrega.
- [ ] **Expor HTTP e cookies:** allowlist de redirect, `Referrer-Policy`, cookie
  seguro, middleware e resposta sem enumeração de contas.
- [ ] **Operar e testar:** integração PostgreSQL, cenários concorrentes, crash
  recovery, logs redigidos, métricas, alertas e runbook.

### Roteiro de implementação detalhado

1. Fixar e validar as políticas de autenticação: criação automática ou conta
   preexistente, TTL, invalidação de links anteriores, retenção e política de
   retry de entrega.
2. Configurar as políticas no bootstrap por ambiente e injetá-las nos casos de
   uso e no worker.
3. Fechar as portas criptográficas: aleatoriedade com `crypto/rand`, hash de
   token e segredo de sessão, HMAC de e-mail, cifragem versionada e origem
   externa das chaves.
4. Criar a outbox genérica: migration, entidade, portas e repositório para
   eventos com payload cifrado, lease, tentativas e agendamento.
5. Implementar `IdentityAccessUnitOfWork` com `pgx.Tx`, expondo usuário, token
   e outbox na mesma transação.
6. Concluir `RequestMagicLink`: localizar ou criar a identidade conforme a
   política, persistir somente o hash do token e criar o evento de entrega
   cifrado na mesma transação.
7. Implementar o worker da outbox: reservar eventos, enviar depois do commit,
   confirmar sucesso ou reagendar falha com backoff e limite de tentativas.
8. Concluir `ConsumeMagicLink`: consumir condicionalmente no SQL, criar a
   sessão na mesma transação e limpar o segredo de entrega.
9. Implementar o ciclo de vida de sessões: autenticar, revogar uma sessão e
   revogar todas as sessões, com hash, expiração e identificação do dispositivo.
10. Expor HTTP: solicitar e consumir magic link, sessão atual, logout, cookie
    seguro, allowlist de redirects, `Referrer-Policy` e middleware das rotas
    privadas.
11. Operar e testar: integração PostgreSQL, concorrência, recuperação após
    crash, retries, logs redigidos, métricas, alertas e runbook; executar
    `go test ./...` e `go vet ./...`.

> [!tip] Bizo 1 — não segure transação aberta durante o envio
>
> `FOR UPDATE SKIP LOCKED` serve para reivindicar o evento; a chamada ao
> provedor de e-mail acontece **depois do commit** da lease. Enviar com a
> transação aberta prende conexões, bloqueia retries e amplifica indisponibilidade
> do provedor.

> [!tip] Bizo 2 — o consumo precisa ser protegido também no SQL
>
> A regra do domínio é necessária, mas não basta sob concorrência. O consumo
> deve usar uma atualização condicional equivalente a `consumed_at IS NULL AND
> expires_at > now`, com retorno que permita distinguir ausência, expiração e
> reutilização sem corrida entre leitura e escrita.

> [!tip] Bizo 3 — trate a URL como segredo transitório
>
> Token na query pode vazar por histórico, analytics, proxy ou `Referer`. A
> página de consumo deve usar `Referrer-Policy: no-referrer`, trocar o token logo
> no carregamento e removê-lo do histórico. Nunca registrar URL, cabeçalho ou
> payload de erro que o contenha.

> [!tip] Bizo 4 — a outbox reduz a janela de falha, não elimina duplicidade
>
> O worker pode cair depois de o provedor aceitar a mensagem e antes de marcar o
> evento como entregue. O sistema precisa tolerar reenvio: token de uso único,
> template claro e provider idempotency key quando disponível.

> [!tip] Bizo 5 — dados e segredos têm destinos diferentes
>
> A tabela de tokens guarda hash; a outbox guarda somente o token bruto cifrado;
> o e-mail do usuário fica cifrado no registro do usuário. Nenhuma dessas três
> representações substitui a outra, e todas exigem rotação e limpeza após uso ou
> expiração.

## Escopo técnico

### 1. Modelo e migrations

Criar as tabelas e restrições para:

- `users`: identidade estável, e-mail cifrado, índice cego para lookup, versão
  da chave e datas de criação/atualização;
- `login_tokens`: hash do token, usuário, expiração, consumo e índices para
  consulta e limpeza;
- `sessions`: hash do segredo da sessão, usuário, dispositivo, expiração,
  revogação e datas de uso.
- `outbox_events`: tipo, payload cifrado, versão da chave, tentativas,
  disponibilidade para retry, estado de processamento, erro redigido e datas
  de criação/processamento.

As invariantes críticas devem ser garantidas pelo PostgreSQL. Tokens consumidos
e sessões revogadas não podem voltar a ser válidos sob concorrência.
`LoginToken`, evento de outbox e qualquer criação associada devem confirmar ou
falhar juntos na mesma transação.

O módulo deve definir também ciclo de vida dos dados pessoais: coleta mínima,
retenção limitada ao necessário, exportação e exclusão da conta, com limpeza
de tokens, sessões, dispositivos e registros derivados. Logs, métricas,
traces, réplicas e backups devem passar pela mesma revisão de minimização e
proteção; nenhum segredo ou dado pessoal deve aparecer em texto puro.

### 2. Domínio e portas

Organizar o módulo `auth` por funcionalidade, com entidades e erros de domínio
independentes de HTTP, PostgreSQL, e-mail e cookies. Definir portas pequenas
para relógio, aleatoriedade, hash, repositório transacional, emissor de
mensagens e armazenamento de sessão. O relógio retorna instantes em UTC; datas
civis com fuso do usuário só recebem value object próprio quando houver regra de
calendário no domínio.

Definir uma `IdentityAccessUnitOfWork` que disponibiliza repositórios de
usuário, token e outbox vinculados à mesma transação. A outbox recebe um payload
cifrado contendo o token bruto de entrega; a tabela de `login_tokens` mantém
apenas o hash. O worker é o único consumidor autorizado a descriptografar esse
payload para construir o link e enviar o e-mail.

Casos de uso previstos:

- `RequestMagicLink`: normaliza o e-mail, cria ou encontra a identidade,
  invalida tokens anteriores conforme a política e grava o evento de entrega
  na outbox, sem chamar o provedor de e-mail na transação;
- `ConsumeMagicLink`: valida o token, marca-o como consumido em operação
  atômica e cria uma sessão;
- `AuthenticateSession`: valida a sessão e retorna a identidade;
- `RevokeSession`: encerra a sessão atual;
- `RevokeAllSessions`: encerra todas as sessões da identidade.

### 3. HTTP e composição

Adicionar endpoints para solicitar e consumir magic links, consultar a sessão
atual e sair. O handler apenas traduz entrada, cookie e erros para HTTP; as
regras ficam nos casos de uso.

Adicionar middleware de autenticação que injeta a identidade no contexto para
rotas privadas. `/books` e capítulos continuam acessíveis sem autenticação.

Redirects do magic link devem aceitar somente destinos de uma allowlist
configurada. O contrato precisa impedir open redirect e não deve devolver o
token em logs ou respostas de erro.

### 4. Consumidor da outbox e operação

Implementar um consumidor da outbox no mesmo processo da API, como goroutine
supervisionada no bootstrap. Ele reserva eventos pendentes com `FOR UPDATE SKIP
LOCKED`, descriptografa o payload somente em memória durante a entrega e chama
o emissor de e-mail. A confirmação de entrega marca o evento como processado;
falhas usam retry com backoff e limite de tentativas. A lease e a reserva devem
permitir que mais de uma instância da API consuma eventos com segurança.

Extrair esse consumidor para um processo ou deployment dedicado é uma evolução
operacional, indicada quando isolamento de falhas, disponibilidade durante
reinícios da API ou escala independente justificarem a complexidade adicional.

O desenho é *at-least-once*: duplicidade de envio é possível após falha entre o
provedor aceitar a mensagem e a confirmação no banco. Templates, provedor e
observabilidade devem tratar esse risco. Métricas e alertas mínimos incluem
eventos pendentes, atrasados, falhos e tentativas esgotadas.

### 5. Testes e verificação

Cobrir, no mínimo:

- normalização de e-mail e respostas indistinguíveis;
- token inválido, expirado, consumido e consumo concorrente;
- expiração e revogação de sessão;
- isolamento entre dispositivos e revogação global;
- cookie seguro e middleware em rotas públicas e privadas;
- redirects fora da allowlist;
- integração com PostgreSQL para constraints e transações;
- atomicidade entre criação do token e gravação da outbox;
- reserva concorrente de eventos, retry com backoff e recuperação após crash;
- payload da outbox cifrado, rotação de chave e ausência do token bruto em
  tabelas, logs, métricas e traces;
- comportamento seguro diante de entrega duplicada;
- ausência de segredos nos logs.
- cifragem e decifragem com chave versionada, incluindo rotação sem perda de
  acesso;
- índice cego com HMAC sob chave secreta; não tratar pseudonimização como
  anonimização ou prometer irreversibilidade absoluta;
- retenção, exportação e exclusão dos dados pessoais.

Executar `go test ./...`, `go vet ./...` e os testes de integração com banco
antes de marcar o plano como concluído. Integração em cache ou teste pulado
não comprova execução contra PostgreSQL real.

## Fora deste plano

- senha, OAuth, login social ou MFA;
- recuperação de conta por suporte manual;
- implementação do cliente Android;
- progresso, sincronização offline, push e lembretes;
- observabilidade avançada; o rate limit básico distribuído via Redis já
  existe e seu endurecimento faz parte desta branch.

O desenho técnico não substitui a definição jurídica de bases legais,
encarregado, prazos de retenção e atendimento a titulares; esses itens devem
ser registrados antes da operação em produção — ver
[[Plans/Active/04 - Privacidade e Consentimento|Plano 04]].

## Privacidade e ciclo de vida na feat/auth

O app é aberto ao público e gratuito, sem finalidade de venda ou captação.
Leitura dispensa conta; conta opcional usa acordo de uso gratuito. Art. 7º, V
é a base definida para dados comuns necessários ao pedido/entrega/sessão.
Não adicionar checkbox de consentimento obrigatório de `conta_acesso`.
Referenciar termos versionados e confirmar controle do e-mail antes de ativar
conta; a criação automática atual deve ser ajustada. Avaliar a associação ao serviço
religioso; se revelar convicção, selecionar hipótese do art. 11.

- [ ] **Base e aviso:** registrar decisão por finalidade; disponibilizar versão
  recuperável do aviso antes da coleta. Ciência do aviso não vira consentimento
  por nomenclatura (LGPD arts. 7º–9º e 11).
- [ ] **Consentimentos quando aplicáveis:** ledger por finalidade/texto, eventos
  de concessão/revogação com ordenação determinística e retenção definida.
  Recusa de opcionais não bloqueia acesso; não coletar preferências de módulos
  ainda indisponíveis. IP/UA não são evidência obrigatória por lei (arts. 6º,
  III, 8º e 18, IX).
- [ ] **Segurança de entrada:** limitar body, rejeitar JSON concatenado, aceitar
  media type JSON com charset, manter resposta neutra, revisar proxy confiável
  e HMAC separado do e-mail no rate limit. Não afirmar que hash simples é
  anonimização (arts. 12 e 46).
- [ ] **Titulares:** conta, exportação, correção com verificação do novo e-mail
  e exclusão autenticadas, com canal para demais direitos. Tratar exclusão de
  outbox/cache e entrega já em andamento; a cascata atual não cobre outbox.
  Os 15 dias do art. 19, II são para declaração completa de confirmação/acesso.
- [ ] **Retenção:** purge parametrizado de tokens/sessões/outbox, segredo de
  entrega removido após uso/expiração e exceções justificadas. Append-only não
  significa conservar prova para sempre (arts. 15–16).
- [ ] **Chaves e logs:** recifrar e-mail e outbox antes de retirar chaves; testes
  de ausência de e-mail/token em logs, erros, métricas e traces (art. 46).
- [ ] **Operação:** runbook de incidentes e exclusão/restauração; validar TLS,
  acesso mínimo, fornecedores/regiões e prazos antes de convites reais (arts.
  33–39, 46 e 48).

O roteiro consolidado e seus critérios de aceite estão no
[[Plans/Active/04 - Privacidade e Consentimento|Plano 04]]. Progresso, push,
analytics e tratamento de menores exigem seus próprios gates antes de ativação;
não precisam ser implementados antecipadamente como funcionalidades desta branch.

## Critérios de conclusão

- Uma pessoa consegue solicitar e consumir um magic link válido uma única vez.
- Um token nunca é persistido em texto puro nem aparece em logs.
- A criação do token e o agendamento da entrega são atômicos; o worker consegue
  recuperar falhas sem expor o token bruto fora do payload cifrado da outbox.
- A sessão criada pode ser validada, expirada e revogada por dispositivo.
- Rotas privadas rejeitam requisições sem sessão válida.
- O catálogo público permanece funcionando sem conta.
- Titular consegue consultar, corrigir, exportar e solicitar exclusão com
  efeitos sobre tokens, sessões, outbox e cache; purge tem testes de execução.
- Migrations, testes, configuração e documentação de operação estão versionados.

---

◀ [[Plans/Active/_Index|Planos Ativos]] · próxima: [[Plans/Archive/_Index|Arquivo]] ▶
