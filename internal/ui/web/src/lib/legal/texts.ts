// The built-in terms of use and privacy notice of a server, in the three
// locales. They describe what the software does (one session cookie, where
// data goes); who runs the server comes from its settings (legal.operator,
// legal.contact). {operator} and {contact} are filled in when shown.
import type { Locale } from '#lib/i18n/index.svelte.js';

export type Doc = { title: string; updated: string; intro: string; sections: { h: string; p: string[] }[] };
export const LEGAL_VERSION = '2026-12-28';

export const terms: Record<Locale, Doc> = {
	en: {
		title: 'Terms of use',
		updated: 'Version of 28 December 2026',
		intro: 'These terms apply to this server. By creating an account or using it, you agree to them.',
		sections: [
			{ h: 'Who runs this server', p: ['This server runs capivaraflow, open-source software, and is run by {operator}. The authors of the software do not run this server, cannot see what is on it and are not a party to these terms.'] },
			{ h: 'Your account', p: ['Accounts are created by invitation. Keep your password to yourself: what is done with your account is treated as done by you. Tell the operator at once if you think someone else has used it.'] },
			{ h: 'What you may do here', p: ['You may build automations, tables and apps for lawful purposes.', 'You may not use this server to break the law, send messages people did not ask for, attack or probe other systems, reach data of workspaces you do not belong to, or use so much of the server that others cannot work.'] },
			{ h: 'Your content', p: ['What you create and store here stays yours. The operator keeps it only to run the service for you.', 'You answer for the data you bring in, including personal data of other people, and for having the right to use the accounts and keys you connect.'] },
			{ h: 'Automations act in your name', p: ['A published automation runs without anyone watching: it sends messages, changes data and runs commands as you set it up. Test it before publishing. You answer for what it does.'] },
			{ h: 'The AI assistant', p: ['When you use the assistant or an AI step, the conversation and the parts of your work it needs are sent to the AI service configured on this server. What a model writes can be wrong: review it before relying on it.'] },
			{ h: 'No warranty', p: ['The service is provided as it is. It can stop, lose data or behave unexpectedly, and to the extent the law allows the operator and the authors of the software are not liable for losses that follow. Keep your own copies of what matters (workflows, apps and tables can be exported).'] },
			{ h: 'Ending', p: ['You may stop using the server at any time and ask the operator to close your account and delete what you keep here. The operator may close an account that breaks these terms. A closed account can no longer sign in.'] },
			{ h: 'Changes and contact', p: ['The operator may change these terms; the version date above says when. Questions go to {contact}.'] }
		]
	},
	'pt-BR': {
		title: 'Termos de uso',
		updated: 'Versão de 28 de dezembro de 2026',
		intro: 'Estes termos valem para este servidor. Ao criar uma conta ou usá-lo, você concorda com eles.',
		sections: [
			{ h: 'Quem opera este servidor', p: ['Este servidor roda o capivaraflow, um software de código aberto, e é operado por {operator}. Os autores do software não operam este servidor, não têm acesso ao que está nele e não são parte destes termos.'] },
			{ h: 'Sua conta', p: ['As contas são criadas por convite. Não compartilhe sua senha: o que for feito com a sua conta é considerado feito por você. Avise o operador imediatamente se achar que outra pessoa a usou.'] },
			{ h: 'O que você pode fazer aqui', p: ['Você pode criar automações, tabelas e apps para fins lícitos.', 'Você não pode usar este servidor para violar a lei, enviar mensagens não solicitadas, atacar ou sondar outros sistemas, acessar dados de workspaces dos quais não faz parte, nem consumir o servidor a ponto de impedir o trabalho dos outros.'] },
			{ h: 'Seu conteúdo', p: ['O que você cria e guarda aqui continua sendo seu. O operador o mantém apenas para prestar o serviço a você.', 'Você responde pelos dados que traz para cá, inclusive dados pessoais de terceiros, e por ter o direito de usar as contas e chaves que conecta.'] },
			{ h: 'As automações agem em seu nome', p: ['Uma automação publicada roda sem ninguém olhando: envia mensagens, altera dados e executa comandos conforme você configurou. Teste antes de publicar. Você responde pelo que ela fizer.'] },
			{ h: 'O assistente de IA', p: ['Quando você usa o assistente ou um passo de IA, a conversa e as partes do seu trabalho necessárias são enviadas ao serviço de IA configurado neste servidor. O que um modelo escreve pode estar errado: revise antes de confiar.'] },
			{ h: 'Sem garantia', p: ['O serviço é oferecido como está. Ele pode parar, perder dados ou se comportar de forma inesperada e, até onde a lei permitir, o operador e os autores do software não respondem pelos prejuízos decorrentes. Guarde suas próprias cópias do que importa (fluxos, apps e tabelas podem ser exportados).'] },
			{ h: 'Encerramento', p: ['Você pode deixar de usar o servidor a qualquer momento e pedir ao operador que encerre a sua conta e apague o que você guarda aqui. O operador pode encerrar uma conta que descumpra estes termos. Uma conta encerrada não entra mais.'] },
			{ h: 'Mudanças e contato', p: ['O operador pode alterar estes termos; a data da versão acima indica quando. Dúvidas: {contact}.'] }
		]
	},
	es: {
		title: 'Términos de uso',
		updated: 'Versión del 28 de diciembre de 2026',
		intro: 'Estos términos se aplican a este servidor. Al crear una cuenta o usarlo, los aceptas.',
		sections: [
			{ h: 'Quién opera este servidor', p: ['Este servidor ejecuta capivaraflow, un software de código abierto, y lo opera {operator}. Los autores del software no operan este servidor, no pueden ver lo que contiene y no son parte de estos términos.'] },
			{ h: 'Tu cuenta', p: ['Las cuentas se crean por invitación. No compartas tu contraseña: lo que se haga con tu cuenta se considera hecho por ti. Avisa al operador de inmediato si crees que otra persona la ha usado.'] },
			{ h: 'Qué puedes hacer aquí', p: ['Puedes crear automatizaciones, tablas y apps con fines lícitos.', 'No puedes usar este servidor para infringir la ley, enviar mensajes no solicitados, atacar o sondear otros sistemas, acceder a datos de espacios de trabajo a los que no perteneces, ni consumir el servidor hasta impedir el trabajo de los demás.'] },
			{ h: 'Tu contenido', p: ['Lo que creas y guardas aquí sigue siendo tuyo. El operador lo conserva solo para prestarte el servicio.', 'Respondes de los datos que traes, incluidos los datos personales de terceros, y de tener derecho a usar las cuentas y claves que conectas.'] },
			{ h: 'Las automatizaciones actúan en tu nombre', p: ['Una automatización publicada se ejecuta sin que nadie la vigile: envía mensajes, cambia datos y ejecuta comandos tal como la configuraste. Pruébala antes de publicarla. Respondes de lo que haga.'] },
			{ h: 'El asistente de IA', p: ['Cuando usas el asistente o un paso de IA, la conversación y las partes de tu trabajo que hagan falta se envían al servicio de IA configurado en este servidor. Lo que escribe un modelo puede ser erróneo: revísalo antes de fiarte.'] },
			{ h: 'Sin garantía', p: ['El servicio se ofrece tal cual. Puede detenerse, perder datos o comportarse de forma inesperada y, en la medida en que la ley lo permita, el operador y los autores del software no responden de las pérdidas que se deriven. Guarda tus propias copias de lo importante (flujos, apps y tablas se pueden exportar).'] },
			{ h: 'Finalización', p: ['Puedes dejar de usar el servidor en cualquier momento y pedir al operador que cierre tu cuenta y borre lo que guardas aquí. El operador puede cerrar una cuenta que incumpla estos términos. Una cuenta cerrada ya no puede iniciar sesión.'] },
			{ h: 'Cambios y contacto', p: ['El operador puede cambiar estos términos; la fecha de la versión de arriba indica cuándo. Dudas: {contact}.'] }
		]
	}
};

export const privacy: Record<Locale, Doc> = {
	en: {
		title: 'Privacy and cookies',
		updated: 'Version of 28 December 2026',
		intro: 'What this server keeps about you, why, and the one cookie it uses.',
		sections: [
			{ h: 'Who is responsible', p: ['{operator} runs this server and decides how the data on it is used. Requests about your data go to {contact}.'] },
			{ h: 'What is kept', p: ['Your account: name, e-mail address and a scrambled form of your password (the password itself is never stored).', 'What you create: workflows, tables, apps, pictures, conversations with the assistant and the saved credentials of the services you connect, which are stored encrypted.', 'A record of activity: who changed what and when, with the network address the request came from, and the history of what each automation ran.'] },
			{ h: 'Why', p: ['To let you sign in, run what you build, show you what happened and keep the server safe. Nothing is used for advertising and nothing is sold.'] },
			{ h: 'Who else receives data', p: ['The AI service configured on this server, when you use the assistant or an AI step: it receives the conversation and the parts of your work needed to answer.', 'The services your own automations talk to, with the data you tell them to send.', 'Nobody else, unless the law requires it.'] },
			{ h: 'Cookies', p: ['One cookie, capivaraflow_session, keeps you signed in. It is strictly necessary, cannot be read by scripts, and lasts up to 30 days or until you sign out.', 'Your browser also remembers a few preferences on your device (language, light or dark mode, the side menu, the last model chosen). They are not sent anywhere.', 'There are no analytics, advertising or third-party cookies, so there is nothing to accept or refuse.'] },
			{ h: 'How long', p: ['Until you delete it, or the operator does. Closing an account stops it from signing in and keeps its name, its e-mail address and the record of what it did: ask the operator if you want those deleted too. Copies can remain in the server\'s backups until those are replaced.'] },
			{ h: 'Your rights', p: ['You can ask the operator to see, correct, export or delete your data, and to explain how it is used. Data protection laws such as the LGPD and the GDPR give you these rights; you can also complain to your data protection authority.'] }
		]
	},
	'pt-BR': {
		title: 'Privacidade e cookies',
		updated: 'Versão de 28 de dezembro de 2026',
		intro: 'O que este servidor guarda sobre você, por quê, e o único cookie que ele usa.',
		sections: [
			{ h: 'Quem é o responsável', p: ['{operator} opera este servidor e decide como os dados nele são usados (é o controlador). Pedidos sobre os seus dados: {contact}.'] },
			{ h: 'O que é guardado', p: ['Sua conta: nome, e-mail e uma forma embaralhada da sua senha (a senha em si nunca é armazenada).', 'O que você cria: fluxos, tabelas, apps, imagens, conversas com o assistente e as credenciais salvas dos serviços que você conecta, que ficam cifradas.', 'Um registro de atividade: quem alterou o quê e quando, com o endereço de rede de onde veio o pedido, e o histórico do que cada automação executou.'] },
			{ h: 'Por quê', p: ['Para você entrar, rodar o que construiu, ver o que aconteceu e manter o servidor seguro. Nada é usado para publicidade e nada é vendido.'] },
			{ h: 'Quem mais recebe dados', p: ['O serviço de IA configurado neste servidor, quando você usa o assistente ou um passo de IA: ele recebe a conversa e as partes do seu trabalho necessárias para responder.', 'Os serviços com que as suas próprias automações conversam, com os dados que você manda enviar.', 'Ninguém mais, salvo exigência legal.'] },
			{ h: 'Cookies', p: ['Um cookie, capivaraflow_session, mantém você conectado. Ele é estritamente necessário, não pode ser lido por scripts e dura até 30 dias ou até você sair.', 'Seu navegador também guarda algumas preferências no seu aparelho (idioma, modo claro ou escuro, o menu lateral, o último modelo escolhido). Elas não são enviadas a lugar nenhum.', 'Não há cookies de análise, de publicidade nem de terceiros, portanto não há nada para aceitar ou recusar.'] },
			{ h: 'Por quanto tempo', p: ['Até você apagar, ou o operador apagar. Encerrar uma conta impede que ela entre e mantém o nome, o e-mail e o registro do que ela fez: peça ao operador se quiser que isso também seja apagado. Cópias podem permanecer nos backups do servidor até serem substituídas.'] },
			{ h: 'Seus direitos', p: ['Você pode pedir ao operador para ver, corrigir, exportar ou apagar os seus dados, e para explicar como são usados. Leis como a LGPD e o GDPR garantem esses direitos; você também pode reclamar à autoridade de proteção de dados (no Brasil, a ANPD).'] }
		]
	},
	es: {
		title: 'Privacidad y cookies',
		updated: 'Versión del 28 de diciembre de 2026',
		intro: 'Qué guarda este servidor sobre ti, por qué, y la única cookie que usa.',
		sections: [
			{ h: 'Quién es el responsable', p: ['{operator} opera este servidor y decide cómo se usan los datos que contiene. Las solicitudes sobre tus datos: {contact}.'] },
			{ h: 'Qué se guarda', p: ['Tu cuenta: nombre, correo y una forma cifrada irreversible de tu contraseña (la contraseña en sí nunca se almacena).', 'Lo que creas: flujos, tablas, apps, imágenes, conversaciones con el asistente y las credenciales guardadas de los servicios que conectas, que se almacenan cifradas.', 'Un registro de actividad: quién cambió qué y cuándo, con la dirección de red desde la que llegó la petición, y el historial de lo que ejecutó cada automatización.'] },
			{ h: 'Por qué', p: ['Para que puedas iniciar sesión, ejecutar lo que construyes, ver lo ocurrido y mantener seguro el servidor. Nada se usa para publicidad y nada se vende.'] },
			{ h: 'Quién más recibe datos', p: ['El servicio de IA configurado en este servidor, cuando usas el asistente o un paso de IA: recibe la conversación y las partes de tu trabajo necesarias para responder.', 'Los servicios con los que hablan tus propias automatizaciones, con los datos que les indicas enviar.', 'Nadie más, salvo que la ley lo exija.'] },
			{ h: 'Cookies', p: ['Una cookie, capivaraflow_session, mantiene tu sesión iniciada. Es estrictamente necesaria, los scripts no pueden leerla y dura hasta 30 días o hasta que cierres sesión.', 'Tu navegador también recuerda algunas preferencias en tu dispositivo (idioma, modo claro u oscuro, el menú lateral, el último modelo elegido). No se envían a ningún sitio.', 'No hay cookies de analítica, de publicidad ni de terceros, así que no hay nada que aceptar o rechazar.'] },
			{ h: 'Cuánto tiempo', p: ['Hasta que lo borres tú, o lo borre el operador. Cerrar una cuenta le impide iniciar sesión y conserva el nombre, el correo y el registro de lo que hizo: pide al operador que también lo borre si lo quieres. Pueden quedar copias en las copias de seguridad del servidor hasta que se reemplacen.'] },
			{ h: 'Tus derechos', p: ['Puedes pedir al operador ver, corregir, exportar o eliminar tus datos, y que te explique cómo se usan. Leyes como el RGPD y la LGPD te dan estos derechos; también puedes reclamar ante tu autoridad de protección de datos.'] }
		]
	}
};
