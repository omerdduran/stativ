(function(){
  'use strict';
  var doc=document;
  var live=doc.querySelector('[data-live]');
  function announce(msg){
    if(!live){return;}
    live.textContent='';
    window.setTimeout(function(){live.textContent=msg;},20);
  }
  function reveal(el){ if(el){el.removeAttribute('hidden');} }

  /* theme */
  var themeBtn=doc.querySelector('[data-theme-toggle]');
  var themeLabel=themeBtn?themeBtn.querySelector('[data-theme-label]'):null;
  var mqLight=window.matchMedia?window.matchMedia('(prefers-color-scheme: light)'):null;
  function getPref(){
    try{return localStorage.getItem('stativ-theme')||'system';}catch(e){return 'system';}
  }
  function setPref(p){
    try{if(p==='system'){localStorage.removeItem('stativ-theme');}else{localStorage.setItem('stativ-theme',p);}}catch(e){}
    applyTheme();
  }
  function applyTheme(){
    var p=getPref();
    var resolved=p==='light'?'light':(p==='dark'?'dark':((mqLight&&mqLight.matches)?'light':'dark'));
    doc.documentElement.setAttribute('data-theme',resolved);
    if(themeBtn){
      themeBtn.setAttribute('aria-label','Color theme: '+p+'. Click to change.');
      themeBtn.title='Theme: '+p+' (click to switch)';
    }
    if(themeLabel){themeLabel.textContent='Theme: '+p;}
  }
  if(themeBtn){
    reveal(themeBtn);
    applyTheme();
    themeBtn.addEventListener('click',function(){
      var p=getPref();
      var next=p==='system'?'light':(p==='light'?'dark':'system');
      setPref(next);
      announce('Theme set to '+next);
    });
    if(mqLight){
      if(mqLight.addEventListener){mqLight.addEventListener('change',applyTheme);}
      else if(mqLight.addListener){mqLight.addListener(applyTheme);}
    }
  }

  /* copy helpers */
  function copyText(text){
    if(navigator.clipboard&&navigator.clipboard.writeText){
      return navigator.clipboard.writeText(text).then(function(){return true;},function(){return fallbackCopy(text);});
    }
    return Promise.resolve(fallbackCopy(text));
  }
  function fallbackCopy(text){
    var ta=doc.createElement('textarea');
    ta.value=text;ta.setAttribute('readonly','');
    ta.style.position='fixed';ta.style.left='-9999px';ta.style.top='0';
    doc.body.appendChild(ta);ta.select();
    var ok=false;
    try{ok=doc.execCommand('copy');}catch(e){ok=false;}
    doc.body.removeChild(ta);
    return ok;
  }
  function codeText(){
    var lines=doc.querySelectorAll('[data-code] .cl');
    if(!lines.length){return '';}
    var parts=[];
    for(var i=0;i<lines.length;i++){parts.push(lines[i].textContent);}
    return parts.join('\n');
  }
  function flashButton(btn,ok,label){
    if(!btn){return;}
    var original=label||btn.textContent;
    if(btn.dataset.copyTimer){window.clearTimeout(Number(btn.dataset.copyTimer));}
    btn.textContent=ok?'Copied':(original+' failed');
    announce(ok?(label||'Copy')+' copied':(label||'Copy')+' failed');
    btn.dataset.copyTimer=String(window.setTimeout(function(){btn.textContent=original;},1400));
  }
  function bindCopyButtons(){
    var btns=doc.querySelectorAll('[data-copy],[data-copy-code],[data-copy-permalink]');
    for(var i=0;i<btns.length;i++){
      (function(btn){
        reveal(btn);
        btn.addEventListener('click',function(){
          var original=btn.textContent;
          var text='';
          if(btn.hasAttribute('data-copy-code')){text=codeText();}
          else if(btn.hasAttribute('data-copy-permalink')){
            var hash=window.location.hash||'';
            if(!hash){var first=doc.querySelector('[data-code] .ln');hash=first?first.getAttribute('href'):'';}
            text=window.location.href.split('#')[0]+hash;
          } else {text=btn.getAttribute('data-copy')||'';}
          copyText(text).then(function(ok){
            btn.textContent=ok?'Copied':(original+' failed');
            announce(ok?(btn.getAttribute('data-copy-label')||'Copy')+' copied':(btn.getAttribute('data-copy-label')||'Copy')+' failed');
            window.setTimeout(function(){btn.textContent=original;},1400);
          });
        });
      })(btns[i]);
    }
    void flashButton;
  }
  bindCopyButtons();

  /* homepage repository filtering */
  var filterInput=doc.querySelector('[data-repo-filter]');
  if(filterInput){
    reveal(filterInput);
    var cards=doc.querySelectorAll('[data-repo-card]');
    var status=doc.querySelector('[data-filter-status]');
    var empty=doc.querySelector('[data-filter-empty]');
    var applyFilter=function(){
      var q=(filterInput.value||'').trim().toLowerCase();
      var shown=0;
      for(var i=0;i<cards.length;i++){
        var hay=(cards[i].getAttribute('data-search')||cards[i].textContent||'').toLowerCase();
        var match=!q||hay.indexOf(q)!==-1;
        cards[i].hidden=!match;
        if(match){shown++;}
      }
      if(status){status.textContent=q?(shown+' of '+cards.length+' repositories shown'):'';}
      if(empty){empty.hidden=!(q&&shown===0);}
    };
    filterInput.addEventListener('input',applyFilter);
    filterInput.addEventListener('keydown',function(e){
      if(e.key==='Escape'){filterInput.value='';applyFilter();filterInput.blur();}
    });
  }

  /* line permalinks and ranges */
  var codeRoot=doc.querySelector('[data-code]');
  if(codeRoot){
    var selectedFrom=null;
    var lines=Array.prototype.slice.call(doc.querySelectorAll('[data-code] .line'));
    function lineNumber(el){return Number(el.id.replace(/^L/,''))||0;}
    function clearSelected(){
      for(var i=0;i<lines.length;i++){lines[i].classList.remove('selected');}
    }
    function highlightRange(from,to){
      clearSelected();
      if(!from){return;}
      if(!to||to<from){to=from;}
      var active=doc.activeElement;
      for(var i=0;i<lines.length;i++){
        var n=lineNumber(lines[i]);
        if(n>=from&&n<=to){lines[i].classList.add('selected');}
      }
      void active;
    }
    function parseHash(){
      var h=window.location.hash||'';
      var m=/^#L(\d+)(?:-L(\d+))?$/.exec(h);
      if(!m){clearSelected();return;}
      var from=Number(m[1]);
      var to=m[2]?Number(m[2]):from;
      if(to<from){var t=from;from=to;to=t;}
      selectedFrom=from;
      highlightRange(from,to);
      var target=doc.getElementById('L'+String(from));
      if(target&&target.scrollIntoView){target.scrollIntoView({block:'center'});}
    }
    var lineLinks=doc.querySelectorAll('[data-code] .ln');
    for(var li=0;li<lineLinks.length;li++){
      lineLinks[li].addEventListener('click',function(e){
        var line=this.closest('.line');
        if(!line){return;}
        var n=lineNumber(line);
        var hash='#L'+n;
        if(e.shiftKey&&selectedFrom){
          var from=Math.min(selectedFrom,n),to=Math.max(selectedFrom,n);
          hash='#L'+from+'-L'+to;
          if(history.pushState){history.pushState(null,'',hash);}else{window.location.hash=hash;}
          highlightRange(from,to);
        } else {
          selectedFrom=n;
          if(history.pushState){history.pushState(null,'',hash);}else{window.location.hash=hash;}
          highlightRange(n,n);
        }
        if(e.preventDefault){e.preventDefault();}
      });
    }
    window.addEventListener('hashchange',parseHash);
    parseHash();
    doc.addEventListener('keydown',function(e){
      var tag=(e.target&&e.target.tagName||'').toLowerCase();
      var typing=tag==='input'||tag==='textarea'||tag==='select'||(e.target&&e.target.isContentEditable);
      if(e.key==='y'&&!typing&&!e.ctrlKey&&!e.metaKey&&!e.altKey&&!doc.querySelector('dialog[open]')){
        var hash=window.location.hash||'';
        if(!hash){var first=doc.querySelector('[data-code] .ln');hash=first?first.getAttribute('href'):'';}
        var link=window.location.href.split('#')[0]+hash;
        copyText(link).then(function(ok){announce(ok?'Line permalink copied':'Could not copy line permalink');});
      }
    });
  }

  /* file finder */
  var finder=doc.querySelector('[data-finder]');
  var finderOpen=doc.querySelector('[data-finder-open]');
  var filesMeta=doc.querySelector('meta[name="stativ-files-url"]');
  if(finder&&finderOpen&&filesMeta){
    reveal(finderOpen);
    var finderURL=filesMeta.getAttribute('content');
    var input=finder.querySelector('#finder-input');
    var results=finder.querySelector('[data-finder-results]');
    var fstatus=finder.querySelector('[data-finder-status]');
    var closeBtn=finder.querySelector('[data-finder-close]');
    var files=null,loading=false,loadError=false,activeIndex=-1,lastFocus=null;

    function putBackdrop(){
      if(!finder.showModal){finder.classList.add('finder-fallback');}
    }
    function showFinder(){
      lastFocus=doc.activeElement;
      putBackdrop();
      if(finder.showModal){try{finder.showModal();}catch(e){}}
      else{finder.setAttribute('open','');}
      finder.removeAttribute('hidden');
      if(input){input.focus();input.select();}
      if(!files&&!loading){
        loading=true;
        if(fstatus){fstatus.textContent='Loading file index…';}
        fetch(finderURL).then(function(r){
          if(!r.ok){throw new Error('HTTP '+r.status);}
          return r.json();
        }).then(function(data){
          files=Array.isArray(data)?data:[];
          loading=false;
          renderFinder();
        }).catch(function(){
          loading=false;loadError=true;
          if(fstatus){fstatus.textContent='Could not load the file index.';}
        });
      }
    }
    function closeFinder(){
      if(finder.close){try{finder.close();}catch(e){}}
      else{finder.removeAttribute('open');}
      finder.classList.remove('finder-fallback');
      if(lastFocus&&lastFocus.focus){lastFocus.focus();}
    }
    function normalize(s){return (s||'').toLowerCase();}
    function renderFinder(){
      if(!results){return;}
      results.textContent='';
      activeIndex=-1;
      var q=normalize(input?input.value:'');
      if(!files){return;}
      var matches=[];
      var terms=q.split(/\s+/).filter(Boolean);
      for(var i=0;i<files.length&&matches.length<300;i++){
        var item=files[i];
        var hay=normalize(item.p);
        var ok=true;
        for(var t=0;t<terms.length;t++){
          if(hay.indexOf(terms[t])===-1){ok=false;break;}
        }
        if(ok){matches.push(item);}
      }
      if(fstatus){
        if(!q){fstatus.textContent=files.length+' paths indexed. Type to filter.';}
        else if(matches.length===300){fstatus.textContent='Showing first 300 matches. Refine the search.';}
        else{fstatus.textContent=matches.length+' match'+(matches.length===1?'':'es');}
      }
      for(var j=0;j<matches.length;j++){
        var it=matches[j];
        var li=doc.createElement('li');
        var a=doc.createElement('a');
        a.href=it.u;
        a.setAttribute('role','option');
        a.setAttribute('data-index',String(j));
        var name=doc.createElement('span');
        name.textContent=it.p;
        var kind=doc.createElement('span');
        kind.className='kind';
        kind.textContent=it.t==='dir'?'directory':it.t;
        a.appendChild(name);a.appendChild(kind);
        li.appendChild(a);
        results.appendChild(li);
      }
      if(matches.length){setActive(0);}
    }
    function setActive(idx){
      var opts=results.querySelectorAll('a[role="option"]');
      if(!opts.length){activeIndex=-1;return;}
      if(idx<0){idx=opts.length-1;}
      if(idx>=opts.length){idx=0;}
      activeIndex=idx;
      for(var i=0;i<opts.length;i++){
        if(i===idx){opts[i].setAttribute('aria-selected','true');if(opts[i].scrollIntoView){opts[i].scrollIntoView({block:'nearest'});}}
        else{opts[i].removeAttribute('aria-selected');}
      }
    }
    if(finderOpen){finderOpen.addEventListener('click',showFinder);}
    if(closeBtn){closeBtn.addEventListener('click',closeFinder);}
    if(finder.addEventListener){finder.addEventListener('cancel',function(e){e.preventDefault();closeFinder();});}
    if(input){
      input.addEventListener('input',renderFinder);
      input.addEventListener('keydown',function(e){
        if(e.key==='ArrowDown'){e.preventDefault();setActive(activeIndex+1);}
        else if(e.key==='ArrowUp'){e.preventDefault();setActive(activeIndex-1);}
        else if(e.key==='Enter'){
          var opts=results.querySelectorAll('a[role="option"]');
          if(opts.length&&activeIndex>=0){e.preventDefault();window.location.href=opts[activeIndex].href;}
        } else if(e.key==='Escape'){e.preventDefault();closeFinder();}
      });
    }
    doc.addEventListener('keydown',function(e){
      var tag=(e.target&&e.target.tagName||'').toLowerCase();
      var typing=tag==='input'||tag==='textarea'||tag==='select'||(e.target&&e.target.isContentEditable);
      if(e.key==='f'&&!typing&&!e.ctrlKey&&!e.metaKey&&!e.altKey){
        e.preventDefault();showFinder();
      } else if(e.key==='/'&&!typing&&!e.ctrlKey&&!e.metaKey&&!e.altKey){
        var q=doc.querySelector('[data-repo-filter]');
        if(q){e.preventDefault();q.focus();}
      }
    });
  } else {
    doc.addEventListener('keydown',function(e){
      var tag=(e.target&&e.target.tagName||'').toLowerCase();
      var typing=tag==='input'||tag==='textarea'||tag==='select'||(e.target&&e.target.isContentEditable);
      if(e.key==='/'&&!typing&&!e.ctrlKey&&!e.metaKey&&!e.altKey){
        var q=doc.querySelector('[data-repo-filter]');
        if(q){e.preventDefault();q.focus();}
      }
    });
  }

  /* optional relative-time enhancement preserves absolute text without JS */
  /* Sirius star animation: idle until pointer interaction */
  var pre=doc.querySelector('[data-star-art]');
  var star=doc.querySelector('[data-star]');
  if(pre&&star){
    var text=pre.textContent||'';
    var fragment=doc.createDocumentFragment();
    for(var i=0;i<text.length;i++){
      var ch=text[i];
      if(ch===' '||ch==='\n'){fragment.appendChild(doc.createTextNode(ch));continue;}
      var cell=doc.createElement('span');
      cell.className='star-cell';
      cell.textContent=ch;
      fragment.appendChild(cell);
    }
    pre.replaceChildren(fragment);
    pre.classList.add('is-live');
    var spans=Array.from(pre.querySelectorAll('.star-cell'));
    var cells=[];
    var metrics={radius:52,rippleMax:260,ring:40};
    function measure(){
      var box=pre.getBoundingClientRect();
      metrics.radius=Math.max(22,box.width*0.16);
      metrics.rippleMax=box.width*1.05;
      metrics.ring=Math.max(20,box.height*0.2);
      cells=spans.map(function(el){
        var rect=el.getBoundingClientRect();
        return {el:el,x:rect.left-box.left+rect.width/2,y:rect.top-box.top+rect.height/2,g:-1};
      });
    }
    measure();
    var resizeTimer=0;
    window.addEventListener('resize',function(){
      window.clearTimeout(resizeTimer);
      resizeTimer=window.setTimeout(measure,150);
    });
    var state={px:-9999,py:-9999,hover:false,ripple:null,running:false};
    function paint(now){
      var rippleRadius=-1;
      if(state.ripple){
        if(now>=state.ripple.until){state.ripple=null;}
        else{rippleRadius=((now-state.ripple.start)/620)*metrics.rippleMax;}
      }
      for(var i=0;i<cells.length;i++){
        var cell=cells[i],glow=0;
        if(state.hover){
          var dx=cell.x-state.px,dy=cell.y-state.py,d=Math.sqrt(dx*dx+dy*dy);
          if(d<metrics.radius){glow=Math.pow(1-d/metrics.radius,1.5);}
        }
        if(state.ripple&&rippleRadius>=0){
          var rx=cell.x-state.ripple.x,ry=cell.y-state.ripple.y,rd=Math.sqrt(rx*rx+ry*ry);
          var ring=1-Math.abs(rd-rippleRadius)/metrics.ring;
          if(ring>0){glow=Math.max(glow,Math.min(1,ring*1.4));}
        }
        var step=glow<0.05?0:Math.round(glow*10)/10;
        if(step!==cell.g){
          cell.g=step;
          cell.el.style.setProperty('--g',step.toFixed(2));
        }
      }
      if(state.hover||state.ripple){window.requestAnimationFrame(paint);}
      else{state.running=false;}
    }
    function kick(){if(!state.running){state.running=true;window.requestAnimationFrame(paint);}}
    var finePointer=window.matchMedia('(hover: hover) and (pointer: fine)');
    var reducedMotion=window.matchMedia('(prefers-reduced-motion: reduce)');
    function place(clientX,clientY){
      var box=pre.getBoundingClientRect();
      state.px=clientX-box.left;state.py=clientY-box.top;
    }
    star.addEventListener('pointermove',function(e){
      if(!finePointer.matches)return;
      state.hover=true;place(e.clientX,e.clientY);kick();
    });
    star.addEventListener('pointerleave',function(){state.hover=false;kick();});
    star.addEventListener('pointerdown',function(e){
      if(reducedMotion.matches)return;
      place(e.clientX,e.clientY);
      var now=performance.now();
      state.ripple={x:state.px,y:state.py,start:now,until:now+620};
      kick();
    });
  }
})();
