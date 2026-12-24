-- Workgraph for Rex 0.1.0. Loaded by a managed include in init.lua.
local function forHost(binary, profile, host, rehearsal)
  local function cli(args, input)
    local argv = {binary, "--profile", profile, "--json"}
    for _, arg in ipairs(args) do table.insert(argv, arg) end
    local planning = args[1]=="rex" and args[2]=="edit-preview"
    local resolving = args[1]=="run" and args[2]=="--preview"
    local answering = args[1]=="submit" and input and input.action and input.action.replyOnly
    local opts = {timeout = planning and 510 or resolving and 450 or answering and 270 or 40}
    if input then opts.stdin = type(input)=="string" and input or assert(rex.json.encode(input)) end
    local result, err = rex.exec(argv, opts)
    if not result then error(err) end
    local data = rex.json.decode(result.stdout)
    if not result.ok then
      error(data and data.message or "Workgraph unavailable. Run workg rex doctor.")
    end
    if not data or data.hostId ~= host then error("Workgraph host changed") end
    return data
  end
  local function enabled(values, action)
    for _, name in ipairs(values or {}) do if name == action then return true end end
    return false
  end
  local function pick(title, options)
    if #options == 0 then return nil, "No eligible targets" end
    return rex.ui.pick{title=title, items=options}
  end
  local function skip(reason) return {skipped=reason or "cancelled"} end
  local function input(title, value, button)
    local t, reason = rex.ui.input{title=title, value=value, placeholder="Enter text", confirm=button or "Send"}
    if not t or not t:match("%S") then return nil, reason or "empty" end
    return t
  end
  local function open(ref)
    local args = {"rex", "open"}
    if ref then table.insert(args, ref) end
    return cli(args)
  end
  -- The operator chose this action by its name or typed its text. Send it
  -- with no second question.
  local function send(data, action)
    if not enabled(data.commands,action.kind) then return skip("Unavailable on this host") end
    return cli({"submit"},{hostId=host,commandId=data.commandId,action=action})
  end
  -- The host made this plan, and the operator did not see it before. Show the
  -- plan as the one row of a list. Enter starts it. Esc cancels.
  local function preview(data, action, title, button, detail)
    if not enabled(data.commands,action.kind) then return skip("Unavailable on this host") end
    local selected, why=pick(title,{{id="send",title=button,subtitle=detail}})
    if selected~="send" then return skip(why) end
    return cli({"submit"},{hostId=host,commandId=data.commandId,action=action})
  end
  local function projects(data)
    local rows={}
    if enabled(data.commands,"project-add") then
      table.insert(rows,{id="add",title="Subscribe to a checkout…",subtitle="On the work host"})
    end
    for j,p in ipairs(data.projects) do
      local state=p.stale and "unavailable" or p.autoPaused and "paused" or p.coordinator=="stopped" and "idle" or p.coordinator
      table.insert(rows,{id=tostring(j),title=p.name,subtitle=state,detail=p.githubRepository or p.group})
    end
    local choice,why=pick("Subscriptions",rows)
    if choice=="add" then
      local path,reason=input("Trusted checkout · /path or ~/path · existing work may start",nil,"Subscribe")
      if not path then return skip(reason) end
      return send(data,{kind="project-add",path=path})
    end
    local p=data.projects[tonumber(choice)]
    if not p then return skip(why) end
    return preview(data,{kind="project-remove",projectId=p.projectId,version=p.version,confirmed=true},
      p.name.." · keep files and history","Unsubscribe and forget check override",p.projectId)
  end
  local function discover(data)
    local category,why=pick("Find GitHub work",{
      {id="all",title="Reviews and assigned issues"},
      {id="reviews",title="Review requests"},
      {id="assigned",title="Assigned issues"},
    })
    if not category then return skip(why) end
    local args={"discover"}
    if category~="all" then table.insert(args,"--"..category) end
    local result=cli(args)
    local rows={}
    for j,w in ipairs(result.warnings or {}) do
      table.insert(rows,{id="warning"..j,title=w})
    end
    for j,item in ipairs(result.items) do
      local label=item.kind=="reviews" and "Review" or "Assigned"
      table.insert(rows,{id=tostring(j),title=item.title,subtitle=label.." · "..item.project,detail=item.url})
    end
    if #result.items==0 then table.insert(rows,{id="empty",title="No matches in registered projects"}) end
    local key,reason=pick("GitHub · select to preview",rows)
    local item=result.items[tonumber(key)]
    if not item then return skip(reason) end
    if item.kind=="reviews" then
      local match=cli({"rex","resolve"},{hostId=host,url=item.url,projectId=item.projectId})
      return preview(data,match.action,item.project.." · "..match.action.headSha:sub(1,8),"Queue private review",item.url)
    end
    return preview(data,{kind="import",projectId=item.projectId,urls={item.url}},item.project,"Import and start work",item.url)
  end
  local perform
  local delivery
  local function reply(data,v,text,explicit)
    local request=text:match("^%s*(.-)%s*$")
    local plan=cli({"rex","edit-preview"},{hostId=host,target=v.target,instructions=request,explicit=explicit})
    local function matches(t)
      return t and t.projectId==v.target.projectId and t.issueId==v.target.issueId and t.version==v.target.version
    end
    if not matches(plan.target) then return skip("Card changed. Preview again.") end
    if not explicit and plan.intent=="deliver" then return delivery(data,v) end
    local a,pr=plan.action,v.pullRequest
    if plan.intent=="pr-actions" then
      local proposal=a and a.proposal
      if explicit or not proposal or a.kind~="pr-actions" or not matches(a.target) or a.instructions~=request
         or not enabled(v.actions,"follow-up") or not pr or pr.changed or not pr.headSha
         or proposal.headSha~=pr.headSha or proposal.url~=pr.url or not proposal.id or a.confirmed
         or not plan.confirmation or plan.confirmation=="" or proposal.confirmation~=plan.confirmation then
        return skip("PR preview changed. Preview again.")
      end
      local rows={{id="confirm",title="Confirm GitHub actions",subtitle=pr.headSha:sub(1,12)}}
      for line in proposal.confirmation:gmatch("[^\n]+") do
        table.insert(rows,{id="line"..#rows,title=line})
      end
      local choice,reason=pick(pr.url,rows)
      if choice~="confirm" then return skip(reason) end
      a.confirmed=true
      return send(data,a)
    end
    if not a or not matches(a.target) or a.instructions~=request or not enabled(v.actions,a.kind)
        or (a.kind~="review-edits" and a.kind~="follow-up" and a.kind~="review-again") then
      return skip("Follow-up changed. Preview again.")
    end
    if a.kind~="follow-up" and (not pr or pr.changed or not pr.headSha or a.headSha~=pr.headSha or a.url~=pr.url) then
      return skip("Review changed. Preview again.")
    end
    if a.kind=="review-edits" and (not v.reviewTask or not a.workspaceVersion) then return skip("Review changed. Preview again.") end
    local scope=request
    for _,ref in ipairs(a.references or {}) do
      scope=scope.."\nRead-only reference · "..ref.path.." · "..ref.commit:sub(1,12)
    end
    if a.pushReviewedHead or a.operation then
      if explicit or not pr or pr.changed or not pr.headSha or plan.headSha~=pr.headSha or plan.url~=pr.url
         or not plan.confirmation or plan.confirmation=="" or (a.pushReviewedHead and
           (not enabled(data.capabilities,"review-edit-push") or a.pushReviewedHead~=pr.headSha)) then
        return skip("Check the PR before confirming.")
      end
      return preview(data,a,pr.url,plan.confirmation,pr.headSha:sub(1,8).." · "..scope)
    end
    if a.references then return preview(data,a,pr.url,"Start local edits",scope) end
    return send(data,a)
  end
  delivery=function(data,v)
    if not enabled(data.commands,"deliver") or not enabled(v.actions,"deliver") then return skip("No verified change for a new PR") end
    local plan=cli({"deliver","--preview",v.ref})
    local a=plan.action
    if not a or a.kind~="deliver" or not a.confirmed or not a.target
        or not a.commitMessage or not a.title or not a.body
        or a.target.version~=v.target.version or a.target.issueId~=v.target.issueId
        or a.target.projectId~=v.target.projectId then return skip("Result changed. Inspect it again.") end
    -- The list shows the plan of the host. Enter on the first row publishes it.
    local rows={
      {id="send",title="Push branch and open PR",subtitle=a.title,detail=a.branch},
      {id="view",title="Inspect local result",subtitle=plan.stat,detail=a.tree:sub(1,12)},
    }
    for _,part in ipairs({{"Commit",a.commitMessage},{"PR description",a.body}}) do
      for line in part[2]:gmatch("[^\n]+") do
        table.insert(rows,{id="line"..#rows,title=line,subtitle=part[1]})
      end
    end
    local choice,why=pick("Open PR in "..a.repository.." → "..a.baseBranch,rows)
    if choice=="view" then return open(v.ref) end
    if choice~="send" then return skip(why) end
    return cli({"submit"},{hostId=host,commandId=data.commandId,action=a})
  end
  local function pull_name(url)
    return (url:gsub("^https://github.com/",""):gsub("/pull/","#"))
  end
  local function review_batch(data, choice)
    local action=choice.action
    local items=action.items
    if not enabled(data.commands,"review-batch") or not items or #items<1 or #items>20 then
      return skip("Private review batch unavailable")
    end
    local options={{id="start",title="Start "..#items.." private review"..(#items==1 and "" or "s"),subtitle=choice.location}}
    for index,item in ipairs(items) do
      local detail=item.headSha:sub(1,8)
      if item.after then detail="After "..pull_name(item.after).." · "..detail end
      table.insert(options,{id=tostring(index),title=pull_name(item.url),subtitle=item.title,detail=detail})
    end
    while true do
      local key,why=pick(choice.label,options)
      if key=="start" then return cli({"submit"},{hostId=host,commandId=data.commandId,action=action}) end
      local item=items[tonumber(key)]
      if not item then return skip(why) end
      local detail={{id="back",title="Back to batch"},{id="url",title=item.url,subtitle=item.headSha}}
      if item.after then table.insert(detail,{id="parent",title="Waits for "..pull_name(item.after)}) end
      pick(item.title,detail)
    end
  end
  local function new_task(data, ctx)
    local text,why=input("What would you like to do?",nil,"Preview")
    if text then text=text:match("^%s*(.-)%s*$") end
    if not text then return skip(why) end
    if text:lower()=="make a pr" then return perform(ctx,"deliver") end
    if text:lower()=="review this" then return perform(ctx,"review") end
    local plans=cli({"run","--preview","-"},text)
    local selected=plans.choices[1]
    -- The choice of a workspace from a list is the decision of the operator.
    local chosen=false
    if #plans.choices>1 then
      local options={}
      for j,choice in ipairs(plans.choices) do
        table.insert(options,{id=tostring(j),title=choice.location,subtitle=choice.label})
      end
      local key,reason=pick("Choose a workspace",options)
      selected=plans.choices[tonumber(key)]
      if not selected then return skip(reason) end
      chosen=true
    end
    if selected and selected.action.kind=="review-batch" then
      if #plans.choices~=1 or (plans.via~="slack" and selected.action.description~=text) then return skip("Batch changed. Preview again.") end
      return review_batch(data,selected)
    end
    if not selected or (selected.action.kind~="review" and (selected.action.kind~="run" or selected.action.description~=text)) then
      return skip("Task changed. Preview again.")
    end
    if chosen then return send(data,selected.action) end
    if selected.action.kind=="review" then
      return preview(data,selected.action,selected.label,"Queue private review",selected.location)
    end
    return preview(data,selected.action,selected.label,"Start task",selected.location.." · "..text)
  end
  -- One entry for catch-up, reports and linked PRs. Selecting a row opens
  -- the referenced work. Canceling or opening details leaves changes unread.
  local function reports()
    local kind="brief"
    while true do
      local result=cli({"rex","report",kind})
      local choices,refs={},{}
      for j,row in ipairs(result.rows or {}) do
        local id=tostring(j)
        table.insert(choices,{id=id,title=row.title,subtitle=row.subtitle})
        refs[id]=row.ref
      end
      if kind=="brief" and result.cursor then
        table.insert(choices,{id="read",title="Mark this brief read",subtitle="On this host, across devices"})
      end
      local sections={brief="Brief",prs="Linked PRs",stats="Quality and cost",usage="Model calls"}
      for _,next_kind in ipairs({"brief","prs","stats","usage"}) do
        if kind~=next_kind then table.insert(choices,{id=next_kind,title=sections[next_kind].."…"}) end
      end
      local choice,why=pick(sections[kind],choices)
      if not choice then return skip(why) end
      if choice=="read" and kind=="brief" and result.cursor then
        return cli({"rex","read-brief"},{hostId=host,cursor=result.cursor})
      elseif refs[choice] then return open(refs[choice])
      elseif sections[choice] then kind=choice
      else return skip("No action on this line") end
    end
  end
  perform = function(ctx, kind, selected_ref)
    if kind == "inbox" then return open() end
    if kind == "status" then
      local report=cli({"status"})
      local rows={}
      for j,line in ipairs(report.lines) do table.insert(rows,{id=tostring(j),title=line}) end
      local notices={}
      for j,n in ipairs(report.hostNotices or {}) do
        local key="notice:"..j
        if n.canReconcile and n.kind=="uncertain-effect" then notices[key]=n end
        table.insert(rows,{id=key,title=notices[key] and "Reconcile merge" or "Host notice",subtitle=n.summary,
          detail=notices[key] and "Read GitHub and record the outcome. No merge or approval is retried." or nil})
      end
      local key=pick("Workgraph status",rows)
      local notice=notices[key]
      if not notice then return report end
      local data=cli({"rex","choices"})
      if rehearsal or not data.session or data.session=="" or ctx.session_id~=data.session then return skip("Open the Workgraph session first") end
      return send(data,{kind="reconcile",receiptId=notice.noticeId})
    end
    if kind == "sample" then
      local x, why = pick("Sample only", {{id="demo",title="Demo · test prompts"}})
      if not x then return skip(why) end
      local t, reason = input("Sample only · enter example text")
      if not t then return skip(reason) end
      return {sample=true, sent=false}
    end
    local data = cli({"rex","choices"})
    local inspect = kind == "inspect"
    if rehearsal and ctx.session_id ~= data.session then return skip("Rehearsal session changed") end
    if not inspect then
      if not data.session or data.session=="" or ctx.session_id ~= data.session then return skip("Open the Workgraph session first") end
      if kind=="projects" then return projects(data) end
      if kind=="discover" then return discover(data) end
      if kind=="brief" then return reports() end
      if not enabled(data.commands,kind) then return skip("Read-only host or unavailable command") end
      if kind=="run" then return new_task(data,ctx) end
    end
    local choices, by_id = {}, {}
    local project = kind=="create" or kind=="import"
    for _, v in ipairs(project and data.projects or data.issues) do
      local latest=kind=="review" and enabled(v.actions,"review-again")
      local eligible = (project and not v.stale) or (not project and (inspect or latest or enabled(v.actions,kind)))
      if eligible and (not rehearsal or (v.attention and v.attention.decisionId and enabled(v.actions,"answer"))) then
        local id = tostring(#choices + 1)
        by_id[id]=v
        local label = project and v.name or v.title
        local detail = project and (v.githubRepository or v.name) or (v.label or v.ref)
        local subtitle = v.attention and v.attention.summary or v.displayState
        if not project and v.group then
          subtitle = v.group.." · "..(v.displayState or v.ref)
          if v.related then subtitle = subtitle.." · "..v.related.title end
        end
        table.insert(choices,{id=id,title=label,detail=detail,subtitle=subtitle})
      end
    end
    local selected, reason
    if selected_ref then
      for id, v in pairs(by_id) do if v.ref==selected_ref.ref and v.target.version==selected_ref.target.version then selected=id end end
      if not selected then return skip("Issue changed. Refresh your selection.") end
    elseif kind=="review" and data.focused and ctx.block_id == data.focused.block then
      for id, v in pairs(by_id) do if v.ref == data.focused.ref then selected=id end end
      if not selected then return skip("No reviewable PR for this issue") end
    else
      selected, reason = pick(project and "Choose a project" or "Choose work",choices)
    end
    local v=by_id[selected]
    if not v then return skip(reason) end
    if kind=="deliver" then return delivery(data,v) end
    if inspect then
      local report=cli({"rex","details"},{hostId=host,target=v.target})
      local runs=rehearsal and {} or {{id="open",title="Open terminal",subtitle=v.ref}}
      local related=not rehearsal and v.related
      if related then
        table.insert(runs,{id="related",title=related.title,subtitle=related.state.." · "..related.ref})
      end
      local links={}
      if not rehearsal then
        for j, link in ipairs(report.links or {}) do
          local id="link:"..j
          links[id]=link.url
          local name=link.label=="PR" and "Open pull request" or "Open original link"
          table.insert(runs,{id=id,title=name,subtitle=link.url})
        end
      end
      local active=not rehearsal and data.session and data.session~="" and ctx.session_id==data.session
      local reply_hint=enabled(data.capabilities,"review-edit-push") and 'Push requests need confirmation' or "Edit requests start local work"
      local plan=active and enabled(v.actions,"approve-plan") and v.attention and v.attention.planId and report.plan
      if plan then
        table.insert(runs,{id="approve-plan",title="Approve plan",subtitle=plan})
      end
      local can_push=active and enabled(data.capabilities,"pr-push") and enabled(v.actions,"follow-up") and v.pullRequest and v.attention and v.attention.kind=="verified"
      if can_push then
        table.insert(runs,{id="push",title="Push verified change",subtitle=v.pullRequest.url})
      end
      if not rehearsal and enabled(v.actions,"review-again") and v.canSuggest then
        table.insert(runs,{id="review-again",title="Ask or request edits…",subtitle=reply_hint})
      end
      if not rehearsal and (enabled(v.actions,"review") or enabled(v.actions,"review-again")) and not v.canSuggest then
        table.insert(runs,{id="review",title="Review latest commit"})
      end
      local editable=enabled(v.actions,"review-edits") and enabled(data.commands,"review-edits")
      if not rehearsal and editable and (not related or related.archived) then
        table.insert(runs,{id="review-edits",title="Start local edits…",subtitle="Separate checkout · no push or PR"})
      end
      if not rehearsal and enabled(v.actions,"follow-up") then
        local title=v.reviewTask and (editable and "Ask or request edits…" or "Ask about this review…") or (v.canSuggest or enabled(v.actions,"review")) and "Start local edits…" or "Follow up…"
        table.insert(runs,{id="follow-up",title=title,subtitle=editable and reply_hint or nil})
      end
      if enabled(v.actions,"deliver") and not rehearsal then table.insert(runs,{id="deliver",title="Make a PR…",subtitle=v.ref}) end
      -- A comment has paragraphs, and the operator must see the full text
      -- before it goes to GitHub. The Inbox has the field for that.
      if enabled(v.actions,"comment") and not rehearsal then table.insert(runs,{id="comment",title="Post comment…",subtitle="Opens the Inbox with the draft"}) end
      if enabled(v.actions,"pull-edits") and not rehearsal then table.insert(runs,{id="pull-edits",title="Start edits…",subtitle="Opens the Inbox with the instructions"}) end
      local can_answer=enabled(v.actions,"answer")
      if can_answer and not rehearsal then table.insert(runs,{id="answer",title="Answer decision",subtitle=v.attention.summary}) end
      for _, run in ipairs(report.runs or {}) do
        table.insert(runs,{id=run.traceId,title=run.role.." · "..run.state,subtitle=run.executionId,detail=run.coverage})
      end
      local chosen, why=pick(v.title,runs)
      if not chosen then return skip(why) end
      if links[chosen] then
        -- Only act on the client where the user picked the displayed URL.
        local url=links[chosen]
        local result,err=rex.client.perform{action="client.url.open",args={url=url}}
        if err then
          rex.ui.input{title="Copy the link",value=url,confirm="Done"}
          return skip("Link shown for copying")
        end
        return result
      end
      if chosen=="open" or chosen=="comment" or chosen=="pull-edits" then return open(v.ref) end
      if chosen=="related" and related then return open(related.ref) end
      if chosen=="approve-plan" and plan then
        return send(data,{kind="approve-plan",target=v.target,planId=v.attention.planId})
      end
      if chosen=="push" and can_push then
        return send(data,{kind="follow-up",target=v.target,instructions="push",operation="push"})
      end
      if chosen=="review-edits" and not rehearsal and enabled(v.actions,"review-edits") then
        if not data.session or data.session=="" or ctx.session_id~=data.session then return skip("Open the Workgraph session first") end
        local value,reason=input("What should change?",report.editRequest)
        if not value then return skip(reason) end
        return reply(data,v,value,true)
      end
      if chosen=="deliver" then return perform(ctx,"deliver",v) end
      if chosen=="answer" then return perform(ctx,"answer",v) end
      if not rehearsal and (chosen=="review-again" or chosen=="review" or chosen=="follow-up") then return perform(ctx,chosen,v) end
      local log=cli({"rex","details"},{hostId=host,target=v.target,trace=chosen})
      local events=rehearsal and {} or {{id="open",title="Open terminal",subtitle=v.ref}}
      for j, event in ipairs(log.events or {}) do
        table.insert(events,{id=tostring(j),title=event.kind.." · "..(event.tool or event.at),subtitle=event.summary,detail=event.outcome})
      end
      local n, cancelled=pick("Execution history",events)
      if not n then return skip(cancelled) end
      if n=="open" then return open(v.ref) end
      local event=log.events[tonumber(n)]
      local next_items=rehearsal and {} or {{id="open",title="Open terminal",subtitle=event.summary}}
      if can_answer then table.insert(next_items,{id="answer",title="Answer decision",subtitle=v.attention.summary}) end
      local next_action, stop=pick(event.tool or event.kind,next_items)
      if next_action=="answer" then return perform(ctx,"answer",v) end
      if next_action=="open" then return open(v.ref) end
      return skip(stop)
    end
    local action = {kind=kind}
    local label = project and v.name or v.ref
    if project then action.projectId=v.projectId else action.target=v.target end
    if kind=="review-again" then
      local pr=v.pullRequest
      if not v.canSuggest or not pr or not pr.headSha or pr.changed then return skip("Review the latest commit first") end
      local value,why=input("Ask about this review or request edits")
      if not value then return skip(why) end
      return reply(data,v,value,false)
    elseif kind=="review" then
      -- The host finds the commit to review. The operator chose the review.
      action=cli({"rex","resolve"}, {hostId=host,target=v.target}).action
    else
      local question=kind=="answer" and v.attention.summary or kind=="import" and "Import HTTPS links · a Slack link copies its full thread" or kind=="create" and "What needs doing?" or "Follow-up instructions"
      local explicit_edit=v.canSuggest==true and selected_ref~=nil
      if kind=="follow-up" and (v.reviewTask or v.canSuggest) then
        question=explicit_edit and "What should change?" or "Ask about this review, preview GitHub feedback or request edits"
      end
      -- The host can draft the answer. Show the draft for the operator to accept or edit.
      local value, why=input(question, kind=="answer" and v.attention.suggestedAnswer or nil)
      if not value then return skip(why) end
      if kind=="follow-up" then return reply(data,v,value,explicit_edit) end
      if kind=="create" then action.description=value
      elseif kind=="import" then
        action.urls={}
        local slack=false
        for link in value:gmatch("%S+") do
          if link:lower():match("^https://[^/]+%.slack%.com/") then slack=true end
          table.insert(action.urls,link)
        end
        if slack and not enabled(data.capabilities,"slack-thread-imports") then
          return skip("Update workgraphd to import Slack threads through Pi")
        end
      else
        action.instructions=value
        if kind=="answer" then action.decisionId=v.attention.decisionId end
      end
    end
    return send(data,action)
  end
  return perform
end

return function(binary, profile, host)
  local perform=forHost(binary,profile,host)
  for _, row in ipairs({
    {"status","Status"}, {"projects","Subscriptions"}, {"discover","Discover"},
    {"inbox","Inbox"}, {"brief","Brief"}, {"run","New task"}, {"create","New project issue"}, {"import","Import"},
    {"review","Review this"}, {"inspect","Inspect run"}, {"deliver","Make a PR"},
    {"answer","Answer decision"}, {"follow-up","Follow up"},
    {"sample","Test prompts with sample data"}
  }) do
    local kind=row[1]
    rex.action{name="workgraph_"..kind:gsub("-","_"),title="Workgraph · "..row[2],
      run=function(ctx) return perform(ctx,kind) end}
  end
  rex.action{name="workgraph_rehearsal",title="Workgraph · Inspect rehearsal",run=function(ctx)
    local session=ctx.session_id
    if not session or session=="" then return {skipped="Join the temporary Workgraph rehearsal first"} end
    local result,err=rex.exec({binary,"--json","rex","rehearsal",session},{timeout=40})
    if not result then error(err) end
    local data=rex.json.decode(result.stdout)
    if not result.ok then return {skipped=data and data.message or "Rehearsal unavailable"} end
    if not data or data.session~=session or not data.profile or data.profile==profile
        or not data.hostId or data.hostId==host then return {skipped="Invalid rehearsal binding"} end
    return forHost(binary,data.profile,data.hostId,true)(ctx,"inspect")
  end}
end
