package http

// auction.cgi okuru is depot.cgi okuru, so the venue reuses the Depot send commands.
var auctionFacility = facility{
	title: "オークション会場", commands: []string{"depot_send_item", "depot_send_money"}, placeLog: true,
	npc: &npcProfile{name: "@ワイルド", words: []string{ // auction.cgi @words
		"ここはオークション会場です。冒険者どうしで品物の売買や交換を行えます。",
		"自動で競り上がる仕組みはありません。やり取りは自由に話し合って進めてください。",
		"相手が品物や代金を本当に持っているかは、「＠しらべる」で確かめられます。",
	}},
}
