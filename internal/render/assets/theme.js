(function(){
  try{
    var pref=localStorage.getItem('stativ-theme')||'system';
    var light=window.matchMedia&&window.matchMedia('(prefers-color-scheme: light)').matches;
    var resolved=pref==='light'?'light':(pref==='dark'?'dark':(light?'light':'dark'));
    document.documentElement.setAttribute('data-theme',resolved);
  }catch(e){}
})();
