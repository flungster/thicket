/* Visual-only additions on top of the prototype. */
(function(){
  const mark = 'mark.svg';
  const el=(t,c,h)=>{const e=document.createElement(t);if(c)e.className=c;if(h!=null)e.innerHTML=h;return e};
  function side(){
    const ws=document.querySelector('.ws'); if(!ws||ws.querySelector('img'))return;
    ws.prepend(Object.assign(el('img'),{src:mark,alt:''}));
    ws.after(el('button','new-page',proto.icon('plus')+'<span>New page</span>'));
    document.querySelector('[data-target="sidebar-page"][data-id="backup"]')?.classList.add('active');
    const f=document.querySelector('.side-foot');
    const tail=[...document.querySelectorAll('#sidebar>.row')].filter(r=>/^(Trash|Settings)$/.test(r.textContent.trim()));
    if(f) f.prepend(...tail);
  }
  function home(){
    const s=document.querySelector('[data-screen="space"]'); if(s.dataset.variant!=='b'||s.querySelector('.home'))return;
    s.querySelector('.space-header').hidden=true;
    const h=el('div','home',`<img src="${mark}" alt=""><h1 class="page-title">Homelab</h1><p>Everything about the home network and its machines.</p>`);
    const ask=el('button','home-ask',`${proto.icon('search')}<span>Find or start a page in Homelab</span><b>${proto.icon('plus')}</b>`);
    h.append(ask); s.prepend(h);
  }
  function chips(){document.querySelectorAll('.coll-table select').forEach(x=>x.className='s-'+x.value.toLowerCase())}
  document.addEventListener('DOMContentLoaded',()=>setTimeout(()=>{
    side();home();chips();
    new MutationObserver(()=>{side();home();chips();
      const p=[...document.querySelectorAll('[data-palette]')].find(e=>e.getClientRects().length),sc=document.querySelector('.scrim');
      if(p&&!sc)document.body.append(el('div','scrim')); if(!p&&sc)sc.remove();
    }).observe(document.body,{childList:true,subtree:true,attributes:true,attributeFilter:['hidden']});
  },0));
})();
/* dark is the default; the theme control still switches to light */
document.documentElement.classList.add('dark');
