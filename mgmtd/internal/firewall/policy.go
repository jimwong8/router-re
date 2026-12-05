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
}
