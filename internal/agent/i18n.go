package agent

// Recovery guidance in the workspace language (config.json "language"). Codes,
// tool names and messages stay in English so agents and logs remain stable.
var recoveryPT = map[string]string{
	"already_dispatched":   "Verifique no provedor se a mensagem saiu. Registre delivered com o recibo ou failed; nunca reenvie enquanto o resultado for unknown.",
	"approval_required":    "Aguarde a aprovação do texto exato (payload_hash). Qualquer mudança exige novo plan e nova aprovação.",
	"budget_exhausted":     "O orçamento diário acabou. Espere o próximo dia (UTC) ou peça ao dono para ajustar os limites.",
	"command_required":     "Informe uma key de idempotência estável para esta intenção e reutilize-a nas novas tentativas.",
	"conflict":             "O registro mudou. Leia a versão atual e reconcilie antes de gravar de novo.",
	"contact_rule":         "Não envie agora. Agende dentro do horário permitido ou depois do intervalo mínimo (scheduled_for), ou consulte o dono.",
	"cycle_incomplete":     "O ciclo terminou com erros parciais. Leia os detalhes e repita só o que falhou.",
	"forbidden":            "Sua identidade não tem essa permissão. Use outra identidade autorizada pelo dono ou peça o escopo.",
	"human_takeover":       "Uma pessoa está cuidando desta conversa. Não envie mensagens até ela devolver (takeover release).",
	"idempotency_conflict": "Essa key já foi usada com outro conteúdo. Repita o conteúdo original ou use uma key nova para uma nova intenção.",
	"invalid_evidence":     "A citação não confere com a fonte atual. Releia o contexto e cite o texto exato; nunca invente citações.",
	"invalid_input":        "Corrija os argumentos; não repita a mesma chamada inválida.",
	"lease_lost":           "Você perdeu a reserva desta ação. Descarte o token e reivindique de novo com uma key nova.",
	"module_disabled":      "Este módulo está desligado na configuração. Peça ao dono para ligá-lo ou siga sem ele.",
	"not_configured":       "Recurso não configurado. Peça ao dono para configurá-lo em config.json.",
	"not_found":            "Registro inexistente ou fora da sua visibilidade. Trabalhe com o que sua identidade enxerga.",
	"operation_failed":     "Falha inesperada. Repita com a mesma key e o mesmo conteúdo; se persistir, avise o dono.",
	"opted_out":            "Essa pessoa pediu para não ser contatada. Nunca mais a contate, por nenhum canal, e retire-a das listas.",
	"read_only":            "Esta fonte é somente leitura. Altere-a pelo sistema de origem.",
	"source_unavailable":   "A fonte de dados está indisponível. Restaure o acesso; não crie uma fonte substituta.",
	"task_changed":         "A tarefa canônica mudou. Leia a versão atual antes de agir.",
	"unavailable":          "O serviço do CRM não respondeu. Verifique se está rodando e repita com a mesma key.",
	"unsupported_tool":     "Ferramenta desconhecida. Consulte crm_status para ver as disponíveis.",
}

func (s Service) localize(r Result) Result {
	if r.Error == nil || s.Brain.Language != "pt-BR" {
		return r
	}
	if t, ok := recoveryPT[r.Error.Code]; ok {
		e := *r.Error
		e.Recovery = t
		r.Error = &e
	}
	return r
}
