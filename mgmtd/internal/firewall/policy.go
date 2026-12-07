package firewall

type Rule struct {
	Chain  string
	Src    string
	Dst    string
	Proto  string
	DPort  string
	Action string
	// Jump 非空时表示这条规则是 `jump <target>`，把包跳到另一条链继续匹配。
	// 目标链必须是已声明的自定义链（不带 hook 的 chain），且跳转图不能有环。
	Jump string
	// Comment 是给人看的备注，不参与 nft 渲染。
	// 之前没有这个字段，保存时备注被静默丢弃——用户在界面上写「这条是给谁开的」，
	// 刷新后就不见了，还以为是页面 bug。
	Comment string
}
