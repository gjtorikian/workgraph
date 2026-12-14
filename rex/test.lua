-- Run with lua test.lua. All Rex and Workgraph calls stay in memory.
local actions, sent, picks, prompts = {}, {}, {}, {}
local ctx={session_id="session:1",block_id="block:1"}
local target={projectId="demo",issueId="i",version="v1"}
local view={hostId="h",session=ctx.session_id,commandId="uuid",commands={"answer","create","follow-up","import","review"},
  projects={{name="Demo",projectId="demo",stale=false}},
  issues={{target=target,title="Example",ref="demo/i",attention={decisionId="d1",summary="Continue?"},actions={"answer","follow-up","review"}}}}
rex={
 action=function(a) actions[a.name]=a.run end,
 json={encode=function(x) return x end,decode=function(x) return x end},
 ui={
  pick=function(opts) assert(#opts.items>0); return table.remove(picks,1),"cancelled" end,
  input=function(opts) assert(opts.title);return table.remove(prompts,1),"cancelled" end,
 },
 exec=function(argv,opts)
  assert(argv[1]=="/path with space/workg")
  assert(not table.concat(argv," "):match("private"))
  local data=view
  if argv[5]=="submit" then table.insert(sent,opts.stdin);data={hostId="h",state="applied"}
  elseif argv[6]=="details" then
    data={hostId="h",runs={{traceId="t",role="tester",state="failed"}},events={{kind="tool-end",tool="read",summary="Missing file"}}}
  elseif argv[6]=="resolve" then data={hostId="h",action={kind="review",url="https://github.com/example/demo/pull/1",headSha="abc"}}
  end
  return {ok=true,stdout=data}
 end,
}
dofile("workgraph.lua")("/path with space/workg","/profile","h")
assert(actions.workgraph_answer({session_id="other"}).skipped)
assert(actions.workgraph_answer(ctx).skipped)
picks={"1"};assert(actions.workgraph_answer(ctx).skipped)
picks={"1","cancel"};prompts={"private"};assert(actions.workgraph_answer(ctx).skipped)
assert(#sent==0)
picks={"1","t","1","answer","send"};prompts={"private"}
assert(actions.workgraph_inspect(ctx).state=="applied")
assert(#sent==1 and sent[1].action.target==target and sent[1].action.decisionId=="d1")
assert(sent[1].commandId=="uuid" and sent[1].action.instructions=="private")
picks={"1","send"};prompts={"https://example.test/a https://example.test/b"}
actions.workgraph_import(ctx)
assert(#sent[2].action.urls==2)
picks={"1","send"};actions.workgraph_review(ctx)
assert(sent[3].action.headSha=="abc")
view.hostId="different"
assert(not pcall(actions.workgraph_answer,ctx) and #sent==3)
print("Rex prompts, cancellation, host checks, drill-down, answers, imports and review passed.")
