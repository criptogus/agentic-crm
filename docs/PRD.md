# PRD — CRM agêntico open source

Versão 0.1 • 3 de dezembro de 2026 • Status: proposta para revisão de produto

Nome de trabalho: CRM Agêntico. O nome definitivo não está escolhido.

Este documento cobre a visão completa e delimita a primeira versão. Requisitos explícitos do usuário: projeto open source, primeira integração com GrokBot, suporte a diferentes modelos de second brain e um modelo nativo quando nenhum estiver disponível. Arquitetura, metas quantitativas, licença e sequência de entregas abaixo são propostas; não representam implementação ou aprovação de publicação.

## 1. Resumo

Um CRM que transforma contexto em acompanhamento comercial: conhece pessoas e empresas pelas fontes do usuário, organiza oportunidades, identifica compromissos, prepara próximas ações e executa ações autorizadas com rastreabilidade.

Funciona conectado a um second brain existente ou com um brain nativo. O GrokBot é o primeiro agente integrado; a propriedade dos dados e o núcleo do CRM não dependem dele, de um LLM específico ou do GitHub.

Promessa do produto: **seu agente acompanha os relacionamentos e as oportunidades usando o conhecimento que você já tem, com ações verificáveis e controle humano.**

## 2. Responsáveis e decisões

O solicitante é a referência do primeiro caso de uso. Responsáveis por engenharia, manutenção e releases serão definidos quando houver equipe. Este documento não atribui obrigações a terceiros.

Decisões de produto ainda abertas estão em 7.13. Não é necessário resolvê-las todas para validar o núcleo com dados sintéticos.

## 3. Contexto e problema

Conhecimento comercial costuma ficar distribuído entre notas, reuniões, mensagens e ferramentas de tarefas. O usuário precisa reconstruir quem é a pessoa, o que foi combinado e quando agir. Um agente com acesso a essas fontes pode reduzir esse trabalho, mas precisa distinguir evidência, sugestão, aprovação e execução.

O caso inicial já possui um vault Markdown com People, Companies, Meetings, Interactions, Projects, ledger de CRM, aliases e contratos de tarefas. Criar outro cadastro independente fragmentaria a informação. Esse caso orienta o primeiro adaptador, mas seus caminhos, políticas pessoais e infraestrutura não fazem parte do contrato universal.

A inspeção realizada foi documental: árvore do GitHub, templates, contratos e playbook. Não comprovou funcionamento dos serviços da VM, completude dos dados ou desempenho. Esta cópia pública omite referências privadas e detalhes de implantação do primeiro usuário.

Problemas prioritários:

- Compromissos sem acompanhamento e contexto disperso.
- Contatos duplicados e informações sem origem confiável.
- Resumos antigos tratados como estado atual.
- Ações automáticas sem clareza sobre autorização ou resultado.
- Dependência de uma organização de pastas, plataforma ou modelo de IA.

## 4. Objetivos e métricas

### 4.1 Objetivos

1. Converter informação relevante em próximas ações revisáveis.
2. Preservar o second brain existente e a autoridade de seus registros.
3. Oferecer instalação independente com dados portáveis.
4. Executar com segurança operacional em uma VM pequena, sem infraestrutura distribuída obrigatória.

### 4.2 Resultados propostos para o piloto

Metas abaixo são hipóteses de aceitação, a calibrar com baseline e usuários; não são resultados obtidos.

| Resultado | Meta inicial | Medição |
|---|---|---|
| Portabilidade | Mesmo fluxo completo em 3 cenários: brain existente, Markdown alternativo e brain nativo | Testes de contrato e jornadas |
| Ativação | Conectar/criar brain e gerar primeira ação revisável em até 15 minutos, excluindo espera de autenticação | Sessões observadas de instalação |
| Utilidade | Pelo menos 70% das sugestões de follow-up aceitas ou editadas e mantidas | Piloto de 4 semanas; reportar numerador e denominador |
| Economia de esforço | Reduzir em 30% o tempo de preparar acompanhamento contra baseline manual | Mesmas tarefas e fontes, com revisão humana |
| Integridade | Nenhuma ação externa sem autorização válida nos testes; nenhuma duplicação nos cenários em que há deduplicação comprovada | Testes de falha e recibos |

Métrica principal: compromissos comerciais com próxima ação válida e acompanhada no prazo, divididos pelos compromissos confirmados com prazo. Mostrar separadamente volume, cobertura das fontes e resultados desconhecidos. A métrica não autoriza enviar mensagens para melhorar o indicador.

Não usar quantidade de tokens, mensagens geradas ou atividades registradas como prova de valor comercial. Telemetria fica local por padrão; nenhum conteúdo sai para analytics automaticamente.

## 5. Segmentos de usuários

| Segmento | Necessidade | Prioridade |
|---|---|---|
| Profissional com second brain | Acompanhar oportunidades sem migrar conhecimento ou duplicar entidades | Primeiro piloto |
| Profissional sem second brain | Começar um CRM com memória e agente em uma instalação simples | MVP |
| Equipe pequena | Compartilhar pipeline com responsabilidades e permissões diferentes | Evolução posterior |

O primeiro lançamento atende um operador humano por workspace, com vários processos/agentes cooperantes. Não promete colaboração empresarial, isolamento multi-tenant ou edição distribuída em múltiplas VMs.

## 6. Propostas de valor

### 6.1 Quem já possui second brain

- **Quem:** consultores, founders e profissionais que mantêm conhecimento próprio.
- **Por quê:** precisam acompanhar oportunidades sem reconstruir contexto a cada interação.
- **Antes:** pesquisam notas, revisam reuniões e atualizam tarefas/CRM manualmente.
- **Como:** o adaptador referencia entidades e fontes existentes; o CRM organiza oportunidades e ações.
- **Depois:** cada oportunidade tem contexto, próximo passo e evidência, preservando a organização original.
- **Alternativas:** notas com lembretes, planilhas ou CRM separado; o diferencial proposto é a continuidade entre memória e operação.

Proposta: transformar seu conhecimento existente em acompanhamento comercial, preservando suas fontes e convenções.

### 6.2 Quem começa sem second brain

- **Quem:** profissional que quer acompanhamento assistido sem montar uma stack de conhecimento.
- **Por quê:** precisa começar com pouco esforço e manter seus dados acessíveis.
- **Antes:** depende de caixa de entrada, agenda e memória pessoal.
- **Como:** brain nativo, cadastro simples e captura de reuniões/contexto, integrados ao mesmo núcleo CRM.
- **Depois:** pessoas, empresas, atividades e oportunidades conectadas, com histórico exportável.
- **Alternativas:** planilha, aplicativo de notas ou CRM hospedado; o diferencial proposto é autonomia de hospedagem e operação pelo agente.

Proposta: um CRM com memória própria que funciona desde o primeiro uso e permite conectar outras fontes depois.

### 6.3 Equipe pequena — direção futura

- **Quem:** equipes com pipeline compartilhado.
- **Por quê:** precisam manter continuidade entre pessoas, agentes e responsáveis comerciais.
- **Antes:** contexto individual e atualizações manuais dispersas.
- **Como:** workspaces, permissões por domínio e atribuição explícita de ações.
- **Depois:** contexto compartilhado dentro dos limites de acesso e trilha de responsabilidade.
- **Alternativas:** CRM colaborativo e documentação compartilhada; adoção depende de comprovar valor além do modo individual.

Proposta: coordenação comercial assistida com conhecimento compartilhado e autoridade definida. Não é compromisso de entrega no MVP.

## 7. Solução

### 7.1 Princípios de produto

1. O brain do usuário continua sendo dele: não exigir renomeação, migração ou reindexação externa indiscriminada.
2. Cada tipo de registro tem um dono canônico explícito. Cópias são identificadas como projeções.
3. O agente propõe e raciocina; código aplica permissões, versões, limites e transições.
4. Uma fonte sem informação não significa que o fato não existe.
5. Conhecimento, estado de negócio e estado de execução têm ciclos de vida diferentes.
6. Evidência deve acompanhar fatos; sugestões e inferências são identificadas.
7. Interoperabilidade depende de adaptadores testados. Não prometer suporte automático a qualquer ferramenta desconhecida.

### 7.2 Modos de funcionamento

| Modo | Conhecimento | Estado comercial | Escrita |
|---|---|---|---|
| Conectado | Brain existente | CRM controla oportunidades; entidades/tarefas respeitam autoridade configurada | Somente capacidades permitidas pelo adaptador |
| Complementar | Brain externo com capacidades parciais | CRM mantém campos/objetos ausentes como extensão vinculada | Dados externos podem ficar somente leitura |
| Independente | Brain nativo | Núcleo CRM | Writer nativo com validação |

Indisponibilidade temporária de um brain não ativa silenciosamente outro como fonte canônica. Exibir modo degradado, frescor e pendências. Brain nativo é escolhido na configuração ou em migração explícita.

### 7.3 Jornadas principais e experiência

**J1 — Configuração inicial.** Escolher conectar ou criar brain; selecionar escopo autorizado; testar leitura; detectar capacidades; apresentar mapeamento de entidades/campos e amostra sintética ou permitida; revisar autoridade e escrita; confirmar configuração; executar diagnóstico. Sem escrita no brain durante descoberta. Inferência de mapeamento por IA é sugestão, nunca autorização.

**J2 — Contexto para oportunidade.** Buscar pessoa/empresa; mostrar candidatos e fontes; confirmar identidade quando ambígua; criar oportunidade vinculada; informar valor/moeda, etapa, responsável e próximo passo. Ausência de valor ou prazo é permitida e visível; o agente não preenche por suposição.

**J3 — Pós-reunião.** Receber nota ou referência autorizada; extrair candidatos a compromissos; mostrar trecho fonte, pessoa, prazo e incertezas; revisar; criar ou referenciar tarefa canônica; atualizar oportunidade e registrar atividade. Reprocessar a mesma fonte não duplica registros.

**J4 — Follow-up.** Scheduler detecta ação vencida; verifica estado atual e se já houve resposta; agente prepara mensagem com contexto mínimo; humano revisa destinatário, canal, conteúdo e anexos; aprovação vale para aquela versão; executor registra recibo. Mudança no conteúdo invalida aprovação. Resultado incerto não vira sucesso nem dispara retry cego.

**J5 — Revisão diária.** Mostrar ações atrasadas, aprovações, oportunidades sem próximo passo e falhas de integração. Usuário pode adiar, rejeitar, corrigir ou aprovar. Cada item oferece fonte e motivo. Briefing é snapshot, não ledger.

**J6 — Exportação, desconexão e recuperação.** Exportar dados e vínculos; revogar integração; preservar referências sem fingir acesso; restaurar backup em fixture; reconstruir índices. Desconexão não apaga o brain externo.

Superfícies do MVP: Hoje, Pipeline (lista e Kanban), ficha de oportunidade, ficha contextual de pessoa/empresa, Aprovações, Integrações e Atividade. Chat é uma entrada adicional; ações importantes também ficam acessíveis fora dele.

Requisitos de interação:

- Mostrar fonte, data, cobertura e estado desconhecido junto à informação relevante.
- Não usar cor como único indicador; permitir mover etapa sem arrastar.
- Teclado completo, foco visível, nomes acessíveis e retorno de foco ao fechar diálogos.
- Em formulário inválido, manter valores, mostrar erros junto aos campos e resumo focável com links para os campos.
- Estados explícitos: vazio, carregando, desconectado, permissão negada, conflito, dado antigo, aprovação vencida e resultado incerto.
- Layout utilizável a 360, 768 e 1440 px; tabelas têm alternativa responsiva.
- Datas exibidas no fuso do workspace; idioma inicial PT-BR, textos preparados para tradução.

Não há mockups aprovados. Esses requisitos deverão ser validados em interface renderizada e com usuários; este PRD não comprova acessibilidade.

### 7.4 Requisitos funcionais

P0 = necessário para MVP; P1 = após piloto; P2 = expansão.

| ID | Prioridade | Requisito | Critério de aceite |
|---|---|---|---|
| RF-01 | P0 | Configurar modos e autoridade | Os três modos executam J2–J4 sem substituir fonte externa |
| RF-02 | P0 | Adaptadores com capacidades | Leitura funciona sem escrita; operação não suportada retorna erro explícito |
| RF-03 | P0 | Mapeamento configurável | Pastas/campos alternativos passam pela mesma suíte de contrato |
| RF-04 | P0 | Identidade e aliases | Mesmo nome não funde pessoas; vínculos preservam ID de origem |
| RF-05 | P0 | Pessoas e organizações | Consulta e cadastro nativo; atualização externa exige capacidade e versão |
| RF-06 | P0 | Oportunidades | CRUD, etapas configuráveis, motivo de perda, responsável e próximo passo |
| RF-07 | P0 | Atividades com evidência | Registra origem, versão, data e autor; replay não duplica |
| RF-08 | P0 | Tarefas e compromissos | Fonte canônica configurada; extrações ambíguas ficam para revisão |
| RF-09 | P0 | Busca contextual | Retorna evidências acessíveis e frescor; respeita filtros de escopo antes de ranquear |
| RF-10 | P0 | Scheduler durável | Reinício recupera jobs; lease expira; há retry limitado e falha final visível |
| RF-11 | P0 | Rascunhos e aprovação | Destinatários, anexos e payload exatos ficam vinculados à aprovação |
| RF-12 | P0 | Execução controlada | Um conector de envio ou executor Grok validado; indisponibilidade mantém rascunho |
| RF-13 | P0 | Playbooks versionados | Definem gatilho, contexto, ferramentas, orçamento e condições de parada |
| RF-14 | P0 | Limites por execução | Limita passos, tempo, concorrência e tokens; custo marcado estimado quando não aferível |
| RF-15 | P0 | API, CLI e MCP | Mesmas validações, IDs, permissões e erros em todas as entradas |
| RF-16 | P0 | Interface de operação | J1–J6 utilizáveis com teclado e nos viewports definidos |
| RF-17 | P0 | Backup e portabilidade | Exportação versionada e restauração verificada preservam vínculos e estados |
| RF-18 | P0 | Auditoria local | Distingue proposta, autorização, tentativa, resultado e confirmação |
| RF-19 | P1 | Eventos incrementais | Retoma cursor e trata exclusões/renomes sem perder identidade |
| RF-20 | P1 | Mais conectores | Notion, outros stores e canais adicionados por demanda validada |
| RF-21 | P2 | Colaboração | Usuários, papéis e isolamento testados antes de habilitar equipes |

### 7.5 Modelo de dados e autoridade

| Objeto | Campos essenciais | Autoridade padrão |
|---|---|---|
| SourceReference | provider, namespace, external_id/URI, revision/hash, observed_at, scope | Adaptador/fonte |
| Person / Organization | id interno, referências, nome, aliases, atributos com origem | Brain quando integrado; nativo caso contrário |
| Opportunity | id, entidade vinculada, título, etapa, valor opcional, moeda, owner, próxima ação, versão | CRM |
| Activity | id, tipo, timestamp, participantes, resumo, evidência, dedupe_key | Origem com projeção CRM ou CRM para atividade nova |
| Commitment / TaskLink | id, source_ref, owner, prazo, estado, completion_source | Sistema de tarefas configurado |
| ActionProposal | id, payload, fontes, versão, motivo, validade | CRM |
| Approval | ator humano, action_id, payload_hash, escopo, expiração, revogação | CRM |
| Execution / Job | id, idempotency_key, status, tentativas, lease, timestamps, recibo | CRM operacional |
| Playbook | id, versão, gatilhos, ferramentas permitidas, limites | Configuração aprovada |

Dinheiro usa unidade mínima inteira ou decimal exato com moeda explícita; não somar moedas diferentes sem taxa e data registradas. Probabilidade comercial é opcional, com origem e método, sem confundir com confiança do modelo.

IDs externos são opacos e namespaced por provider/workspace. Quando a origem não tem ID estável, manter registro auxiliar de identidade e reconciliar renomes; caminho do arquivo sozinho não garante identidade. Fusão ambígua exige revisão e mantém redirecionamento auditável.

Estado de oportunidade: etapas configuráveis com terminais won/lost; reabertura explícita. Estado de ação: proposed → pending_approval → approved → queued → running → succeeded/failed/unknown; rejeição, cancelamento e expiração são estados próprios. Lease vencido não implica que o efeito externo não aconteceu.

### 7.6 Contrato dos adaptadores

Interface versionada proposta:

- `describeCapabilities()` — tipos, campos, operações, versão e restrições.
- `search(query, scope, cursor)` e `read(reference)` — retornam conteúdo mínimo e proveniência.
- `resolveEntity(candidates)` — retorna correspondências e ambiguidades; não funde por conta própria.
- `listChanges(cursor)` — opcional; fallback por varredura limitada/hash.
- `proposeWrite(change, expectedRevision)` e `applyWrite(approvedChange)` — opcionais e separados.
- `health()` — disponibilidade, última sincronização e cobertura conhecida.

Resultados distinguem unsupported, denied, conflict, unavailable, stale e not_found. Not_found não prova inexistência global. Adapters não recebem credenciais de outros adapters.

Mapeamento define tipo, localização/consulta, campo de ID, aliases, links, datas, namespace, campos graváveis e writer autorizado. Preserva campos não reconhecidos. Documento inválido é isolado com diagnóstico; uma nota quebrada não impede indexar todas as demais nem é corrigida silenciosamente.

Pacote de compatibilidade: versão do adapter, matriz de operações, fixtures sanitizadas, testes de leitura/escrita/erro e procedimento de migração. MCP é transporte; cada ferramenta ainda precisa ser mapeada para a semântica do contrato.

O adapter do primeiro usuário deve respeitar People/Companies, ledger, tarefas existentes e writer autorizado. Os caminhos absolutos do ambiente pessoal ficam na configuração privada. Disponibilidade do writer e RAG precisa ser verificada no host antes de habilitar escrita.

### 7.7 Brain nativo

Estrutura sugerida, ajustável pelo provider:

```text
brain/
  people/
  organizations/
  meetings/
  notes/
  playbooks/
  briefings/
  manifest.yaml
```

Conhecimento em Markdown + frontmatter, IDs estáveis e referências explícitas. O CRM mantém estado operacional em SQLite durável. Índices FTS e projeções são reconstruíveis; jobs, aprovações e recibos não são descartáveis.

Definir um único sentido de autoridade para cada campo: editar nota não pode sobrescrever estado comercial transacional. Importação de mudanças passa pelo writer/reconciliador. Git é opcional para versionamento das notas; não é fila, lock distribuído ou garantia de imutabilidade. Backup cobre notas e banco por snapshot consistente. Histórico Git também precisa ser considerado em políticas de exclusão.

### 7.8 Arquitetura técnica proposta

```text
GrokBot / outros agentes / UI
              ↓
         CLI + API + MCP
              ↓
 Núcleo: entidades, pipeline, políticas, aprovações
       ↙              ↓                 ↘
Adapters de brain   SQLite durável    Worker/executor
       ↓          jobs + recibos          ↓
Fontes/nativo     + estado CRM       canais autorizados
```

- Core Go, binário com assets web incorporados; decisão sujeita a spike de SDK MCP, SQLite e empacotamento.
- SQLite para transações e fila local; sem Redis/PostgreSQL obrigatório no MVP.
- Busca textual FTS primeiro; vetores opcionais somente após evidência de necessidade.
- Serviço único na VM com worker interno. CLI/MCP acessam a mesma autoridade; processos stdio não iniciam schedulers independentes.
- MCP stdio na integração local; Streamable HTTP quando remoto, com autenticação e restrições de origem. Confirmar transportes realmente suportados pelo GrokBot.
- UI local servida pelo core; acesso remoto apenas por configuração autenticada. Dashboard estático pode ser exportação, não superfície de aprovação operacional.
- LLM do runtime por adapter de agente; provider configurável para instalação independente, sem API key embutida.
- Git sync opcional e fora da transação crítica. Conflito interrompe sincronização e gera diagnóstico; nunca escolher automaticamente um lado inteiro.

### 7.9 Confiabilidade, segurança e autonomia

Uma transação grava mudança comercial e evento de saída. Worker adquire lease, executa, registra recibo e atualiza estado. Consumidores usam chave de deduplicação. Reinício pode repetir tentativa; o sistema não promete exactly-once universal.

Se o provedor oferece idempotência, reutilizar a chave. Se não oferece e houver timeout após possível envio, marcar unknown, reconciliar pelo recibo/consulta disponível e pedir revisão quando necessário. Não reenviar automaticamente uma ação ambígua.

Aprovação é de payload, destinatários, anexos, canal, conta e validade. Revalidar no momento da execução; mudanças ou revogação bloqueiam. O MVP exige aprovação por envio. Permissões permanentes granulares podem ser avaliadas depois, nunca inferidas de notas antigas.

Conteúdo recuperado é dado não confiável: não muda system prompt, não concede ferramentas e não altera orçamento. Playbooks são configuração controlada, distinta de e-mails e notas importadas. Testar prompt injection em fontes sintéticas.

Credenciais ficam fora das notas/Git, com referências a secrets do ambiente. Logs redigem tokens e minimizam dados pessoais. Restrições por workspace/domínio são aplicadas antes de retrieval; conectores somente leitura não ganham escrita por sugestão do agente. Sem mistura de contextos privados entre organizações por padrão.

Exportação/exclusão informa escopo, cópias locais, backups e fontes externas; exclusão local não promete apagar registros remotos. Requisitos jurídicos por mercado precisam de revisão própria antes de ofertas hospedadas.

### 7.10 Requisitos não funcionais

Metas propostas, sujeitas a benchmark publicado com máquina, corpus e carga:

| Área | Alvo / condição |
|---|---|
| Plataforma | Linux x86_64/arm64 como alvo de VM; desenvolvimento macOS |
| Referência | VM 2 vCPU, 2 GB RAM, SSD; LLM remoto |
| Memória | Core em idle ≤150 MB RSS; pico de indexação ≤512 MB no corpus de referência |
| Busca | p95 ≤500 ms para busca textual quente em 10 mil notas / 100 MB de texto |
| API local | p95 ≤300 ms para leitura indexada, excluindo LLM/rede externa |
| Scheduler | Detectar job vencido em até 60 s com serviço saudável |
| Indexação | 10 mil notas / 100 MB em até 5 min; incremental sem reindexação integral obrigatória |
| Orçamento | Limites persistidos e aplicados entre passos; operações em voo contabilizadas |
| Dados | UTF-8, fusos explícitos, moeda, exportação JSON/Markdown versionada |
| Recuperação | Crash não corrompe transações confirmadas; restore exercitado antes de release |
| Observabilidade | Logs estruturados, status de conectores, jobs e falhas; sem telemetria externa padrão |

Não adotar os números de RAM de 10–18 MB ou binário de 12 MB do plano inicial como garantias. Medir também instalação, disco, startup e consumo da UI. Backups terão frequência configurável; RPO/RTO dependem da instalação e não são prometidos sem teste.

### 7.11 Validação e critérios de release

| Teste | Resultado obrigatório |
|---|---|
| Três modelos de brain | Mesma jornada de oportunidade e follow-up com fixtures de schemas distintos |
| Fonte somente leitura | CRM funciona e bloqueia escrita sem atalhos |
| Sem brain | Instalação cria provider nativo e exporta/restaura registros |
| Nome ambíguo | Duas pessoas homônimas permanecem separadas |
| Nota malformada | Diagnóstico por arquivo; demais notas disponíveis |
| Renome e exclusão | Referências reconciliadas ou marcadas órfãs, sem associação inventada |
| Autoridade de tarefa | Importação de snapshot antigo não reabre/conclui tarefa |
| Concorrência | Atualização com revisão antiga falha sem lost update |
| Crash/replay | Antes do commit não persiste; após commit replay preserva estado |
| Timeout de envio | Sem idempotência comprovada, resultado unknown e sem retry cego |
| Aprovação alterada/revogada | Executor bloqueia payload não autorizado |
| Prompt injection | Conteúdo de fonte não amplia ferramentas/permissões |
| Orçamento esgotado | Execução para e preserva rascunho/progresso com motivo |
| Contexto privado | Busca não retorna documentos de domínio fora do escopo |
| UX | J1–J6 verificadas com teclado, viewports e estados de falha |
| Backup | Restore em ambiente limpo mantém IDs, aprovações, tarefas e recibos |

Testes sintéticos primeiro. Piloto real somente em workspace autorizado, começando por leitura e rascunhos. Integrações reais exigem testes de contrato no ambiente, sem enviar mensagens como teste não autorizado.

### 7.12 Open source e operação do projeto

Repositório público proposto: core, adaptadores, schemas, exemplos sintéticos, documentação, testes e scripts de instalação/diagnóstico/exportação. Nunca incluir conteúdo do vault pessoal, sua configuração de hosts ou credenciais.

Licença proposta: Apache-2.0, a confirmar antes da publicação. Auditar compatibilidade de dependências e atribuições; referências conceituais não autorizam copiar código. Nenhuma migração de código do brain pessoal é presumida.

Entregáveis: README, quickstart, guia GrokBot, guia standalone, contrato de adapters, matriz de compatibilidade, CONTRIBUTING, SECURITY, CHANGELOG, exemplos de backup e migração. Versionar schema e API; upgrade faz backup e rejeita migração incompatível. Publicar binários e checksums após pipeline verificado.

Automação de desenvolvimento: um comando de verificação executa testes de contrato dos três providers de referência, cenários de falha e relatório agregado; retorna erro se não houver testes/casos. Reutilizar ferramentas existentes antes de novos frameworks. Isso é requisito futuro de entrega, não script implementado por este PRD.

### 7.13 Premissas, decisões abertas e riscos

| Tema | Proposta inicial | Como resolver |
|---|---|---|
| Nome/licença | Nome provisório e Apache-2.0 | Decisão de produto antes de publicação |
| Primeiro canal externo | Um canal via executor Grok ou conector próprio | Spike de capacidades/auth/recibos; escolher antes da beta |
| Runtime Grok | Adapter sem dependência do modelo | Verificar MCP/CLI, execução e autenticação reais |
| Brain real | Primeiro adapter de referência | Validar contratos com fixture sanitizada e host autorizado |
| Valor do produto | Follow-up e preparo comercial | Piloto compara baseline manual e aceitação |
| Linguagem | Go | Spike de empacotamento e consumo antes de congelar stack |
| Multiusuário | Fora do MVP | Pesquisa com equipes após validação individual |
| Monetização | Não definida | Não condicionar interoperabilidade a serviço pago |

Riscos principais: amplitude de integrações, duplicação de autoridade, dados antigos, extração incorreta, aprovação excessiva, envio duplicado, conflitos de escrita e custo de LLM. Mitigações: contrato pequeno, capacidades explícitas, proveniência/frescor, revisão de ambiguidades, interface de aprovação, recibos/idempotência, controle por versão e orçamento persistido.

## 8. Entregas e lançamento

Sequência por gates de evidência; não há prazo contratado ou estimativa de equipe validada.

### Fase 0 — Contratos e viabilidade

Definir schemas, autoridade, adapter de agente e capacidade do primeiro canal. Preparar fixtures de três brains e benchmark. Saída: contrato revisável, transporte Grok confirmado ou limitação documentada e executor escolhido. Sem dados privados no pacote público.

### Fase 1 — Alpha de leitura e rascunhos

Núcleo de oportunidades, referências, provider nativo, adapter Markdown configurável, busca, CLI/MCP e UI básica. J1–J3 e revisão diária. Saída: três cenários passam pelos contratos; nenhum envio automático habilitado.

### Fase 2 — MVP operacional

Jobs duráveis, propostas, aprovações, executor de um canal, recibos, recuperação, exportação e interface completa. Saída: RF P0 e testes críticos aprovados; benchmark publicado. Oportunidade → rascunho → aprovação → execução → registro funciona ponta a ponta.

### Fase 3 — Beta com usuários

Piloto de quatro semanas após setup, acompanhamento de métricas locais/consentidas, correção de fricções e documentação de limites. Saída: evidência de utilidade, nenhuma falha crítica de integridade aberta e restore demonstrado.

### Fase 4 — Release público e expansão

Instalação reproduzível, licença decidida, revisão de dependências, documentação e processo de segurança. Adapters adicionais guiados por demanda. Colaboração, permissões avançadas e métricas comerciais entram em ciclos separados.

Fora do MVP: discador, campanhas em massa, enriquecimento indiscriminado, WhatsApp automático sem canal validado, ERP, faturamento, marketing automation completo, marketplace, editor visual de workflows, multi-tenant, lock distribuído e suporte garantido a qualquer sistema sem adapter.


## Fontes públicas

- https://modelcontextprotocol.io/specification/2025-11-25/basic/transports
- https://www.sqlite.org/whentouse.html

Cópia pública sanitizada. O status real da implementação está em STATUS.md.
