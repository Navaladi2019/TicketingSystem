# Desk spike: `if/then` on a published type (option A)

Run in package `internal/metadata` on 2026-12-10. The output is in RFC-037, section 3.

```go
package metadata
import ("testing";"encoding/json")
func sd(schema string) Definition { return Definition{Key:"incident",NumberPrefix:"INC",FixedColumns:map[string]string{"state":"state"},States:StateModel{Initial:"new",States:[]string{"new"}},Schema:json.RawMessage(schema)} }
const props=`"type":"object","additionalProperties":false,"properties":{"state":{"type":"string","enum":["new"]},"category":{"type":"string","enum":["hardware","software"]},"device_model":{"type":"string"%s},"app_name":{"type":"string"}}`
func base(extra string) string { return `{"type":"object","additionalProperties":false,"properties":{"state":{"type":"string","enum":["new"]},"category":{"type":"string","enum":["hardware","software"]},"device_model":{"type":"string","x-nava-rule":{"effect":"SHOW","when":{"field":"category","const":"hardware"}}},"app_name":{"type":"string"}}`+extra+`}` }
func TestSpike(t *testing.T){
 a,err:=Compile(sd(base(""))); t.Log(err)
 ift:=`,"if":{"properties":{"category":{"const":"hardware"}},"required":["category"]},"then":{"required":["device_model"]}`
 b,err:=Compile(sd(base(ift))); t.Log(err)
 t.Log("hw no model:", b.Validate(map[string]any{"state":"new","category":"hardware"}))
 t.Log("hw + model:", b.Validate(map[string]any{"state":"new","category":"hardware","device_model":"x"}))
 t.Log("sw:", b.Validate(map[string]any{"state":"new","category":"software"}))
 t.Log("sw + device_model (option A):", b.Validate(map[string]any{"state":"new","category":"software","device_model":"x"}))
 for _,p:=range [][2]*Compiled{{a,b},{b,a}} { c,ps,e:=Classify(p[0],p[1]); t.Log("classify",c,ps,e) }
 two:=ift[:0]+`,"allOf":[{"if":{"properties":{"category":{"const":"hardware"}},"required":["category"]},"then":{"required":["device_model"]}}]`
 x,_:=Compile(sd(base(two)))
 three:=two[:len(two)-1]+`,{"if":{"properties":{"category":{"const":"software"}},"required":["category"]},"then":{"required":["app_name"]}}]`
 y,err:=Compile(sd(base(three))); c,ps,e:=Classify(x,y); t.Log("add 2nd category rule:",err,c,ps,e)
}
```
