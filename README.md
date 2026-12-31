# Party2 Re (仮称)

ブラウザで遊ぶ、チャットが中心のマルチプレイRPGです。会話もコマンドも、1つの入力欄に打ち込みます。

- **冒険**: 仲間とパーティーを組んでクエストに出かけ、ダンジョンを探索し、封印されたボスに挑みます。
- **成長**: 80を超える職業を渡り歩き、技を覚えます。
- **対戦**: 闘技場でほかのプレイヤーと、ギルド戦でほかのギルドと戦います。
- **暮らし**: 町に家や店を建て、手紙を送り、カジノや錬金、モンスターの世話を楽しみます。

人の代わりに、AIエージェントが同じ [API](docs/api/openapi.json) で遊ぶこともできます。

まだ正式版の前です。変更点は [Releases](https://github.com/witchcraze/party2re/releases)、これからの予定は [Issues](https://github.com/witchcraze/party2re/issues) にあります。

> **In English**: Party2 Re is a chat-driven multiplayer RPG for the browser, written in Go. It is a new implementation inspired by the Japanese CGI game ＠パーティーII. The game's texts are Japanese for now. See [Deployment](docs/operations/deployment.md) to run a server and [Development](docs/development/README.md) to work on it. Issues and pull requests in English are welcome.

## サーバーを動かす

Docker があれば、公開しているイメージで動かせます。手順、HTTPS、更新は [配備](docs/operations/deployment.md)、控えの取り方は [バックアップと復元](docs/operations/backup-and-restore.md) にあります。設定の一覧は [環境変数](docs/development/environment-variables.md) です。

画像は [画像パック](docs/assets/packs.md) として別に用意します。無くても、代わりの絵で遊べます。

## 開発に参加する

[CONTRIBUTING.md](CONTRIBUTING.md) から始めてください。

## 起源とライセンス

このゲームは、Merino氏の＠パーティーIIをもとにしています。ゲームの仕組みを受け継ぎ、プログラムは新しく書いています。元のゲームのコード、文章、画像は使っていません。素晴らしいゲームを作られたMerino氏に感謝します。

ソフトウェアは [MIT License](LICENSE) です。使っている外部のソフトウェアは [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md) にあります。
