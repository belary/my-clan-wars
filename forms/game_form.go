package forms

type JoinForm struct {
	FactionID int64  `json:"faction_id,string" binding:"required,gt=0"`
	Name      string `json:"name" binding:"required,max=64"`
}
type UpgradeForm struct {
	BuildingID int64  `json:"building_id,string" binding:"required,gt=0"`
	RequestID  string `json:"request_id" binding:"required,max=64"`
}
