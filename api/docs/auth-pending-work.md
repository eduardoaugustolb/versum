# Pendências de autenticação e privacidade da API

Atualizado em 2026-11-07. Branch inspecionada: `feat/auth`, HEAD `7046107`, incluindo alterações locais de testes ainda sem commit. Este é o retrato técnico corrente e o roteiro de conclusão; os planos do Vault e a auditoria de outubro preservam contexto histórico. Não representa implementação realizada, aprovação jurídica ou prontidão para produção.

## 1. O que está implementado

| Área | Evidência | Limite atual |
| --- | --- | --- |
| Solicitação HTTP | `internal/transport/httpapi/identityaccess/routes.go`: `POST /auth/magic-link` | É a única rota de autenticação registrada. |
| Emissão transacional | `RequestMagicLink`: usuário, hash do token e evento na mesma unidade de trabalho | Cria usuário antes da confirmação; não recebe versão dos termos. |
| Proteção de dados | E-mail AES-GCM, lookup HMAC versionado, tokens/sessões persistidos como hash, payload cifrado | Recifragem e retirada segura de chaves antigas pendentes. |
| Entrega | Handler, templates HTML/texto, sender Resend e `cmd/worker` | Sem confirmação de entrega real; cliente de confirmação e consumo HTTP ausentes. |
| Outbox | Claims concorrentes, leases, retries limitados, confirmação condicional e remoção de payload terminal | Limpeza por expiração/consumo e retenção dos metadados pendentes. |
| Consumo | `ConsumeMagicLink` e testes PostgreSQL de consumo atômico/concorrente | Não exposto por HTTP. |
| Sessões | `RotateSession`, `RevokeSessionFamily`, repositório e testes | Não equivalem a middleware autenticador, logout global ou gestão por dispositivo prontos. |
| Exclusão | `DeleteUser`, revalidação da sessão sob lock e cascatas do banco | Sem endpoint e sem cobertura de todo o ciclo externo de exclusão. |
| Testes locais adicionais | Inventário em [integration-tests.md](integration-tests.md) | Parte ainda sem commit; validação de 23/10 é histórica, não uma nova execução em 07/11. |

## 2. Ordem de execução

1. Revisar e consolidar os testes locais; atualizar evidências de validação.
2. Fixar contrato de acesso, ativação da conta, HTTP e credenciais de sessão.
3. Conectar consumo, autenticação, rotação e logout; verificar jornada completa.
4. Fechar entrada HTTP, concorrência, logs, proxy e limites.
5. Implementar retenção, limpeza, recifragem e direitos do titular.
6. Implementar consentimentos somente para finalidades efetivamente habilitadas que dependam deles.
7. Reconciliar documentação e reunir evidências operacionais antes do lançamento.

As etapas 2–4 encerram a principal lacuna funcional de auth. As demais não desaparecem por o login funcionar. Consentimentos de um módulo futuro devem estar prontos antes de ativar o tratamento correspondente.

## 3. Contrato de acesso e ativação da conta

- [ ] Definir e documentar representação de pedido/identidade provisória e transição para conta confirmada. Hoje `RequestMagicLink` persiste `User` antes de provar controle do e-mail.
- [ ] Referenciar versão recuperável dos termos no pedido informado; definir como a confirmação vincula essa versão à conta. Separar aceite contratual, ciência do aviso e consentimentos opcionais.
- [ ] Definir expiração/limpeza dos pedidos não confirmados e tratamento dos usuários já persistidos sem confirmação.
- [ ] Explicitar política de múltiplos links: coexistência ou invalidação, efeitos na outbox e comportamento sob concorrência. Não presumir invalidação de links anteriores apenas por existir TTL.
- [ ] Manter leitura pública e resposta de solicitação uniforme para conta existente e inexistente.

Critério de conclusão: testes demonstram que pedir um link não ativa conta, confirmar uma vez ativa a identidade correta, termos são recuperáveis e pedidos abandonados são eliminados conforme regra definida. Decisões existentes: [contrato de acesso](../.lgpd/access-contract.md).

## 4. Consumo HTTP e ciclo de sessão

Os nomes de novas rotas devem ser definidos no contrato; a lista abaixo descreve operações necessárias, sem declarar endpoints existentes.

- [ ] Adaptar `ConsumeMagicLink` ao HTTP e injetá-lo no bootstrap. Definir request, status, erros neutros e emissão da credencial somente após commit.
- [ ] Rejeitar token inexistente, expirado, consumido e vínculo excluído sem expor segredo ou existência da conta. Dois consumos concorrentes devem emitir uma única sessão.
- [ ] Implementar autenticação de sessão no servidor: resolver segredo, validar expiração/revogação/substituição e disponibilizar identidade confiável aos handlers privados.
- [ ] Definir se credencial substituída é recusada nas rotas comuns e quando sua apresentação caracteriza reutilização. Preservar a revogação da família já implementada na rotação.
- [ ] Conectar rotação HTTP a `RotateSession`; documentar expiração absoluta e concorrência. Atualmente a sessão sucessora mantém `ExpiresAt` da anterior; renovação deslizante exigiria decisão explícita.
- [ ] Implementar consulta da sessão atual, listagem mínima das sessões e revogação individual por dispositivo, com autorização por titular.
- [ ] Conectar logout da família a `RevokeSessionFamily`; implementar separadamente logout de todas as famílias. Revogar família não equivale a revogar todas as sessões da conta.
- [ ] Completar cookies web: nome, Path/Domain, HttpOnly, Secure, SameSite, validade e remoção. Definir proteção CSRF e origens permitidas conforme a implantação real.
- [ ] Definir contrato de credenciais do Android em seu plano; evitar expor segredo web em JSON sem necessidade.
- [ ] Manter catálogo público e bloquear rotas privadas sem sessão válida; falhas do banco não devem conceder acesso.

Critério de conclusão: testes HTTP e PostgreSQL cobrem emissão, acesso, expiração, rotação, reutilização, logout e isolamento de usuários/dispositivos. Cookies são emitidos/limpos corretamente; segredo não aparece em logs ou respostas de erro.

## 5. Confirmação no cliente e entrega real

- [ ] Implementar página web de confirmação e integração com o consumo HTTP. O e-mail aponta para `MAGIC_LINK_ACCESS_URL`; o worker não cria a página.
- [ ] Exigir ação explícita para consumir o link, evitando consumo automático por scanners; retirar token da URL/histórico e impedir captura por analytics, referrer, proxy e APM.
- [ ] Validar redirecionamentos e impedir destinos arbitrários; aplicar política de referrer compatível.
- [ ] Testar jornada HTTP → PostgreSQL → worker → servidor de e-mail sintético → consumo → sessão. A suíte atual cobre partes, não essa jornada completa.
- [ ] Validar envio real em ambiente controlado com remetente e credenciais configurados; registrar apenas resultado operacional sem token/endereço pessoal.
- [ ] Cobrir exclusão/consumo concorrentes ao envio. Link deve permanecer inutilizável após exclusão mesmo se o provedor já recebeu a mensagem.
- [ ] Documentar rollout de template, remetente e URL com eventos pendentes: preservar payload de envio sob a mesma chave de idempotência ou drenar antes da alteração.

Critério de conclusão: evidência da jornada completa, recuperação após interrupção e ausência de segundo consumo. A entrega permanece pelo menos uma vez; idempotência do provedor não substitui a confirmação da outbox.

## 6. Entrada, abuso, concorrência e logs

- [ ] Limitar body antes do decode; rejeitar documento JSON adicional e campos inválidos; aceitar media type JSON com charset usando parser apropriado.
- [ ] Definir status/contrato dos erros e testar falhas de dependência. O handler atual exige Content-Type literal e registra erro bruto do caso de uso.
- [ ] Trocar chave Redis derivada de SHA-256 do e-mail por HMAC com segredo separado, namespace e política de rotação que não reinicie inadvertidamente a cota.
- [ ] Definir proxies confiáveis e origem do IP sem aceitar header forjado. Cobrir acesso direto e tráfego pelo proxy.
- [ ] Testar falha fechada do limite de auth, concorrência da cota e expiração; registrar limitações do miniredis frente ao Redis real.
- [ ] Testar duas solicitações simultâneas para o mesmo e-mail no PostgreSQL: um usuário, tokens/eventos consistentes e ausência de erro de transação abortada ao cliente.
- [ ] Sanitizar erros de banco, cache e provedor em todas as fronteiras. Adicionar testes com segredos sintéticos capturando logs e respostas.

Critério de conclusão: body excessivo/concatenado, charset, cache indisponível, headers forjados e concorrência têm respostas previsíveis; nenhum teste captura e-mail, token, cookie ou URL de autenticação em logs públicos.

## 7. Retenção, purge e rotação de chaves

- [ ] Fixar por entidade/estado: prazo, gatilho, exceções e responsável; não confundir expiração lógica com exclusão física.
- [ ] Implementar job em lotes, idempotente e retomável para pedidos não confirmados, tokens, sessões e eventos/metadados da outbox.
- [ ] Limpar payloads de links consumidos, expirados e cancelados mesmo sem processamento bem-sucedido pelo worker; coordenar limpeza com leases e tentativas em curso.
- [ ] Cobrir cache e demais derivados; documentar réplicas, backups e restauração que reaplique exclusões.
- [ ] Implementar recifragem de e-mail e outbox com versão corrente, retomada e verificação. Atualizar lookup não recifra ciphertext antigo.
- [ ] Só retirar chave anterior após verificar dependências de registros, entregas pendentes e backups.

Critério de conclusão: relógio controlado demonstra fronteiras de retenção, repetição não causa efeitos indevidos e falha parcial permite retomada. Rotação mantém leitura/entrega dos dados antigos. Prazos ainda devem ser definidos no [plano de retenção](../.lgpd/retention.md).

## 8. Direitos do titular

- [ ] Implementar consulta autenticada de conta/sessões e exportação compreensível, incluindo termos e consentimentos quando existirem. Nunca exportar hashes, segredos ou chaves.
- [ ] Implementar correção de e-mail com confirmação do novo endereço, atualização atômica de ciphertext/lookup e política de revogação de links/sessões.
- [ ] Expor `DeleteUser` via HTTP com proteção contra requisições indevidas e remoção do cookie; completar limpeza de derivados e coordenação com entregas em andamento.
- [ ] Definir atendimento dos direitos não automatizados: canal, verificação do solicitante, protocolo, responsáveis e registro mínimo da resposta.
- [ ] Definir quais evidências podem permanecer após exclusão, por quanto tempo e sob qual justificativa; não preservar ledger indefinidamente por conveniência.

Critério de conclusão: A não consulta/altera/exclui dados de B; sessão revogada não autoriza exclusão; retry de worker não recria dados; exportação não contém material de autenticação. O caso de uso de exclusão existente é uma parte dessa entrega.

## 9. Consentimentos por finalidade

Não há migrations de versões de política/consentimentos nem módulo/rotas de ledger implementados. O projeto distingue conta opcional por acordo de acesso, aviso de privacidade e consentimentos específicos. Este roteiro registra essa decisão existente; não reavalia nem aprova as bases jurídicas.

### Decisões antes do schema

- [ ] Identificar quais finalidades serão realmente ativadas e quais dependem de consentimento; registrar separadamente conta, progresso, lembretes e analytics.
- [ ] Definir texto específico, versão, necessidade de novo consentimento, efeitos da recusa/revogação e retenção da prova para cada finalidade.
- [ ] Manter módulos dependentes desativados até conclusão dos controles correspondentes; não criar checkbox obrigatório genérico para liberar a conta.

### Modelo e casos de uso

- [ ] Manter versões imutáveis e recuperáveis do texto apresentado: identificador, finalidade, versão, conteúdo/hash e publicação/vigência. Hash sozinho não recupera o texto.
- [ ] Implementar ledger append-only durante a retenção: titular, finalidade, versão, ação conceder/revogar, instante do evento e desempate determinístico.
- [ ] Definir ordenação com revogação prevalecendo no mesmo instante, idempotência e tratamento de concorrência. Não derivar estado somente de `granted_at`.
- [ ] Implementar consulta de finalidades/textos e estado atual, concessão e revogação autenticadas; servidor determina o titular. Nomes das rotas ainda a definir.
- [ ] Rejeitar versão inexistente/incompatível e finalidade desconhecida ou desativada. Não migrar automaticamente concessão para texto materialmente diferente.
- [ ] Minimizar origem/evidências; IP e user-agent não são campos obrigatórios por padrão.

### Efeito operacional e testes

- [ ] Verificar autorização por finalidade no ponto de tratamento; persistir ledger sem conectá-lo ao módulo não conclui a entrega.
- [ ] Propagar revogação a jobs, filas, caches e fornecedores aplicáveis; definir limite para trabalho já iniciado e descarte dos dados conforme decisão registrada.
- [ ] Permitir recusa/revogação opcional sem bloquear leitura pública ou funções independentes.
- [ ] Incluir evidências na consulta/exportação e reconciliar exclusão da conta com retenção justificada da prova.
- [ ] Testar concessão/revogação/reconcessão, repetição idempotente, concorrência, desempate, versão inválida, isolamento, indisponibilidade e bloqueio efetivo do tratamento.

Critério de conclusão: uma finalidade consentida só processa dados com estado válido; revogar produz efeito verificável nos componentes envolvidos. Se nenhuma for habilitada nesta branch, documentar explicitamente esse limite e não marcar o módulo como implementado. Contexto: [revisão do consentimento](../.lgpd/consent/review.md).

## 10. Validação e encerramento

- [ ] Revisar testes locais, helper de schemas isolados e documentação antes de consolidar em commit.
- [ ] Executar suíte sem depender de resultados em cache; PostgreSQL configurado para não pular integrações, detector de corridas e análise estática. Registrar comandos, versão do banco, resultado e skips.
- [ ] Separar evidência de Redis real, miniredis, HTTP local do SDK e entrega real; nenhuma substitui automaticamente a outra.
- [ ] Validar catálogo público após conectar middleware de sessão.
- [ ] Atualizar README, planos ativos, checklist de implementação e limitações conforme cada entrega; registrar itens concluídos com evidência.
- [ ] Antes de lançamento, completar informações factuais de controlador/canais, termos/aviso, fornecedores/regiões, retenção e operação de segredos/backups/incidentes conforme os planos existentes. Minutas não equivalem a publicação.

Auth funcional concluída: solicitar, entregar, confirmar, autenticar, rotacionar e encerrar acesso pela API, com autorização e testes completos. Privacidade/consentimentos concluídos no escopo: ativação/termos, retenção, direitos e controles por finalidade efetivamente habilitada, com efeitos e evidências. Não tratar fechamento de auth como conclusão automática do Plano 04.

## Referências e limites desta atualização

- [Limitações de auth](auth-known-limitations.md)
- [Worker da outbox](outbox-worker.md)
- [Inventário dos testes](integration-tests.md)
- [Checklist histórico da branch](../.lgpd/feat-auth-implementation.md)

Inspeção documental e do código em 07/11; nenhuma suíte foi reexecutada para produzir este roteiro. O inventário de 23/10 registra sua própria validação histórica. Nenhuma rota, migration, política ou aprovação foi criada por esta atualização documental.
