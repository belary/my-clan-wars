package forms

type JoinForm struct {
	MistOnly  bool   `json:"mist_only"`
	FactionID int64  `json:"faction_id,string" binding:"required,gt=0"`
	Name      string `json:"name" binding:"required,max=64"`
}
type BuildForm struct {
	Slot        int    `json:"slot" binding:"required,min=1,max=40"`
	Code        string `json:"code" binding:"required,max=32"`
	TargetLevel int    `json:"target_level" binding:"required,min=1,max=20"`
	RequestID   string `json:"request_id" binding:"required,max=64"`
}
type UpgradeForm struct {
	BuildingID int64  `json:"building_id,string" binding:"required,gt=0"`
	RequestID  string `json:"request_id" binding:"required,max=64"`
}
