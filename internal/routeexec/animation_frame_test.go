package routeexec

import "testing"

func TestAnimationFrameUsesBoundedTimerQueue(t *testing.T) {
	got, err := ExtractByExec([]byte(`export const routes=[];let order=[];const cancelled=window.requestAnimationFrame(()=>fetch("/cancelled"));self.cancelAnimationFrame(cancelled);setTimeout(()=>order.push("timer"),0);requestAnimationFrame(time=>{if(typeof time!=="number"||time<0||order.join()!=="timer")throw Error("frame task order");fetch("/frame");});`), ExecOptions{DocumentHTML: []byte(`<main></main>`)})
	if err != nil || len(got.Requests) != 1 || got.Requests[0].Raw != "/frame" {
		t.Fatalf("err=%v requests=%v", err, got.Requests)
	}
}
