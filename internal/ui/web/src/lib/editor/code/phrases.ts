// CodeMirror's own texts (the find bar, the go-to-line box, folded lines) in
// the panel's languages. English is its default.
const pt: Record<string, string> = {
	Find: 'Localizar', Replace: 'Substituir', next: 'próximo', previous: 'anterior', all: 'todos', 'match case': 'diferenciar maiúsculas',
	regexp: 'expressão regular', 'by word': 'palavra inteira', replace: 'substituir', 'replace all': 'substituir todos', close: 'fechar',
	'current match': 'ocorrência atual', 'on line': 'na linha', 'replaced $ matches': '$ ocorrências substituídas',
	'replaced match on line $': 'ocorrência substituída na linha $', 'Go to line': 'Ir para a linha', go: 'ir',
	'Folded lines': 'Linhas recolhidas', 'Unfolded lines': 'Linhas expandidas', 'Fold line': 'Recolher linha', 'Unfold line': 'Expandir linha',
	'folded code': 'código recolhido', unfold: 'expandir', to: 'até', Completions: 'Sugestões', Diagnostics: 'Problemas', 'No diagnostics': 'Nenhum problema',
	'Control character': 'Caractere de controle', 'Selection deleted': 'Seleção apagada'
};
const es: Record<string, string> = {
	Find: 'Buscar', Replace: 'Reemplazar', next: 'siguiente', previous: 'anterior', all: 'todos', 'match case': 'distinguir mayúsculas',
	regexp: 'expresión regular', 'by word': 'palabra completa', replace: 'reemplazar', 'replace all': 'reemplazar todos', close: 'cerrar',
	'current match': 'coincidencia actual', 'on line': 'en la línea', 'replaced $ matches': '$ coincidencias reemplazadas',
	'replaced match on line $': 'coincidencia reemplazada en la línea $', 'Go to line': 'Ir a la línea', go: 'ir',
	'Folded lines': 'Líneas plegadas', 'Unfolded lines': 'Líneas desplegadas', 'Fold line': 'Plegar línea', 'Unfold line': 'Desplegar línea',
	'folded code': 'código plegado', unfold: 'desplegar', to: 'hasta', Completions: 'Sugerencias', Diagnostics: 'Problemas', 'No diagnostics': 'Ningún problema',
	'Control character': 'Carácter de control', 'Selection deleted': 'Selección borrada'
};
export const phrases = (locale: string): Record<string, string> => (locale.startsWith('pt') ? pt : locale.startsWith('es') ? es : {});
