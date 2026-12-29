// What the pictures of the user guide say in each language: the made-up shop
// of its examples, under the names docs/guide/terms.json gives them. The
// names on the screen itself come from the interface.

/** One text in the three languages, in the order of `langs`. */
const w = (en, pt, es) => ({ en, 'pt-BR': pt, es });

export const langs = ['en', 'pt-BR', 'es'];

export const words = {
	quoteRequests: w('Quote requests', 'Pedidos de orçamento', 'Solicitudes de presupuesto'),
	quoteRequestsAbout: w('Saves what customers ask for', 'Guarda o que os clientes pedem', 'Guarda lo que piden los clientes'),
	quotes: w('Quotes', 'Orçamentos', 'Presupuestos'),
	quotesTable: w('quotes', 'orcamentos', 'presupuestos'),
	request: w(
		'I want a form where customers ask for a quote: name, phone and what they need. Save each answer in a table called Quotes.',
		'Quero um formulário onde os clientes pedem um orçamento: nome, telefone e o que precisam. Guarde cada resposta em uma tabela chamada Orçamentos.',
		'Quiero un formulario donde los clientes pidan un presupuesto: nombre, teléfono y lo que necesitan. Guarda cada respuesta en una tabla llamada Presupuestos.'
	),
	working: w(
		'I will make the form and keep each answer as a row of the table Quotes.',
		'Vou fazer o formulário e guardar cada resposta como uma linha da tabela Orçamentos.',
		'Haré el formulario y guardaré cada respuesta como una fila de la tabla Presupuestos.'
	),
	did: w('Adds the form and saves its answers', 'Coloca o formulário e guarda as respostas', 'Añade el formulario y guarda las respuestas'),
	beforeAsking: w(
		'The form and the table are ready. One thing only you can tell me:',
		'O formulário e a tabela estão prontos. Só falta uma coisa que só você sabe:',
		'El formulario y la tabla están listos. Falta algo que solo sabes tú:'
	),
	question: w('Can a customer leave the phone empty?', 'O cliente pode deixar o telefone em branco?', '¿Un cliente puede dejar vacío el teléfono?'),
	answers: w(
		['No, the phone is required', 'Yes, it is optional'],
		['Não, o telefone é obrigatório', 'Sim, é opcional'],
		['No, el teléfono es obligatorio', 'Sí, es opcional']
	),

	formTitle: w('Ask for a quote', 'Peça um orçamento', 'Pide un presupuesto'),
	formAbout: w('We answer within one working day.', 'Respondemos em até um dia útil.', 'Respondemos en un día laborable.'),
	name: w('Name', 'Nome', 'Nombre'),
	phone: w('Phone', 'Telefone', 'Teléfono'),
	need: w('What do you need?', 'Do que você precisa?', '¿Qué necesitas?'),
	nameKey: w('name', 'nome', 'nombre'),
	phoneKey: w('phone', 'telefone', 'telefono'),
	needKey: w('need', 'pedido', 'pedido'),
	answeredKey: w('answered', 'respondido', 'respondido'),
	formSent: w('Quote asked', 'Orçamento pedido', 'Presupuesto pedido'),
	saveQuote: w('Save the quote', 'Guardar o orçamento', 'Guardar el presupuesto'),
	customers: w(
		[
			['Marta Dias', '555 0101', 'Coffee for 40 people, on the 14th'],
			['Paulo Nunes', '555 0102', '12 kg of beans each month'],
			['Lia Campos', '555 0103', 'Breakfast for a meeting of 15'],
			['Rita Alves', '555 0104', 'Two machines for the office'],
			['Hugo Prado', '555 0105', 'Cups with our name, 200 of them'],
			['Nina Costa', '555 0106', 'A tasting for 8 on Friday']
		],
		[
			['Marta Dias', '555 0101', 'Café para 40 pessoas, no dia 14'],
			['Paulo Nunes', '555 0102', '12 kg de grãos por mês'],
			['Lia Campos', '555 0103', 'Café da manhã para reunião de 15'],
			['Rita Alves', '555 0104', 'Duas máquinas para o escritório'],
			['Hugo Prado', '555 0105', '200 xícaras com o nosso nome'],
			['Nina Costa', '555 0106', 'Degustação para 8 na sexta']
		],
		[
			['Marta Dias', '555 0101', 'Café para 40 personas, el día 14'],
			['Paulo Nunes', '555 0102', '12 kg de granos al mes'],
			['Lia Campos', '555 0103', 'Desayuno para una reunión de 15'],
			['Rita Alves', '555 0104', 'Dos máquinas para la oficina'],
			['Hugo Prado', '555 0105', '200 tazas con nuestro nombre'],
			['Nina Costa', '555 0106', 'Una cata para 8 el viernes']
		]
	),

	orders: w('Orders from the site', 'Pedidos do site', 'Pedidos del sitio'),
	ordersAbout: w('Saves each order and tells the team about the large ones', 'Guarda cada pedido e avisa a equipe dos grandes', 'Guarda cada pedido y avisa al equipo de los grandes'),
	ordersTable: w('orders', 'pedidos', 'pedidos'),
	orderSent: w('Order sent', 'Pedido enviado', 'Pedido enviado'),
	saveOrder: w('Save the order', 'Guardar o pedido', 'Guardar el pedido'),
	isLarge: w('Above 500?', 'Acima de 500?', '¿Más de 500?'),
	tellTeam: w('Tell the team', 'Avisar a equipe', 'Avisar al equipo'),
	thankCustomer: w('Thank the customer', 'Agradecer ao cliente', 'Dar las gracias al cliente'),
	customer: w('Customer', 'Cliente', 'Cliente'),
	customerKey: w('customer', 'cliente', 'cliente'),
	email: w('E-mail', 'E-mail', 'Correo'),
	emailKey: w('email', 'email', 'correo'),
	total: w('Total', 'Total', 'Total'),
	totalKey: w('total', 'total', 'total'),
	largeSubject: w('A large order', 'Um pedido grande', 'Un pedido grande'),
	largeText: w(
		'{{ $json.customer }} ordered {{ $json.total }}. Please call today.',
		'{{ $json.cliente }} pediu {{ $json.total }}. Ligue hoje, por favor.',
		'{{ $json.cliente }} pidió {{ $json.total }}. Llama hoy, por favor.'
	),
	thanksSubject: w('We have your order', 'Recebemos o seu pedido', 'Tenemos tu pedido'),
	thanksText: w('Thank you, {{ $json.customer }}!', 'Obrigado, {{ $json.cliente }}!', '¡Gracias, {{ $json.cliente }}!'),
	mailbox: w('Shop mailbox', 'E-mail da loja', 'Correo de la tienda'),
	mailboxOut: w('Shop mailbox, received', 'E-mail da loja, recebidos', 'Correo de la tienda, recibidos'),
	database: w('Stock database', 'Banco de dados do estoque', 'Base de datos del inventario'),

	discounts: w('Discount requests', 'Pedidos de desconto', 'Solicitudes de descuento'),
	discountsAbout: w('Asks before giving more than 10%', 'Pergunta antes de dar mais de 10%', 'Pregunta antes de dar más del 10 %'),
	discountAsked: w('Discount asked', 'Desconto pedido', 'Descuento pedido'),
	askAna: w('Ask Ana', 'Perguntar à Ana', 'Preguntar a Ana'),
	tellSeller: w('Tell the seller', 'Avisar quem vendeu', 'Avisar a quien vendió'),
	approvalTitle: w('Discount of 15% for Marta Dias', 'Desconto de 15% para Marta Dias', 'Descuento del 15 % para Marta Dias'),
	approvalText: w(
		'Coffee for 40 people, 620 in all. She is a customer since 2023 and asked for 15% less.',
		'Café para 40 pessoas, 620 no total. É cliente desde 2023 e pediu 15% a menos.',
		'Café para 40 personas, 620 en total. Es clienta desde 2023 y pidió un 15 % menos.'
	),

	report: w('Monday report', 'Relatório de segunda', 'Informe del lunes'),
	reportAbout: w('Sends the sales of the week', 'Envia as vendas da semana', 'Envía las ventas de la semana'),
	everyMonday: w('Every Monday at 8', 'Toda segunda às 8h', 'Cada lunes a las 8'),
	readOrders: w('Read the orders', 'Ler os pedidos', 'Leer los pedidos'),
	sendReport: w('Send the report', 'Enviar o relatório', 'Enviar el informe'),
	stock: w('Copy the stock', 'Copiar o estoque', 'Copiar el inventario'),
	stockAbout: w('Brings the stock from the supplier', 'Traz o estoque do fornecedor', 'Trae el inventario del proveedor'),
	everyHour: w('Every hour', 'A cada hora', 'Cada hora'),
	readStock: w('Read the stock', 'Ler o estoque', 'Leer el inventario'),

	appAbout: w('What customers asked for', 'O que os clientes pediram', 'Lo que pidieron los clientes'),
	arrived: w('Quotes this week', 'Orçamentos da semana', 'Presupuestos de la semana'),
	waiting: w('Not answered yet', 'Ainda sem resposta', 'Aún sin respuesta'),
	lastQuotes: w('Latest quotes', 'Últimos orçamentos', 'Últimos presupuestos'),
	period: w('Period', 'Período', 'Período'),
	perDay: w('Quotes per day', 'Orçamentos por dia', 'Presupuestos por día')
};

/** The words of one language, each by its name. */
export const of = (lang) => Object.fromEntries(Object.entries(words).map(([k, v]) => [k, v[lang]]));
