package forms

type FinishForm struct {
	RequestID string `json:"request_id" binding:"required,max=64"`
	Version   string `json:"quote_version" binding:"required,max=64"`
	Price     string `json:"expected_price" binding:"required"`
	Balance   string `json:"expected_balance" binding:"required"`
}
