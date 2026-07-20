registerVisual({
  name: 'Vuurwerk',
  start: function(el, api){
    var c=document.createElement('canvas');
    c.style.cssText='position:absolute;inset:0;width:100%;height:100%';
    el.appendChild(c);
    var x=c.getContext('2d'), self=this, parts=[], cool=0, last=0;
    this._run=true;
    function boom(w,h){
      var cx=w*(0.15+Math.random()*0.7), cy=h*(0.12+Math.random()*0.4);
      var hue=Math.floor(Math.random()*360);
      for(var i=0;i<70;i++){
        var a=Math.random()*6.28, sp=2+Math.random()*6;
        parts.push({px:cx,py:cy,vx:Math.cos(a)*sp,vy:Math.sin(a)*sp,life:1,hue:hue+Math.random()*40});
      }
    }
    function loop(ts){
      if(!self._run)return;
      requestAnimationFrame(loop);
      if(c.width!==el.clientWidth||c.height!==el.clientHeight){c.width=el.clientWidth;c.height=el.clientHeight;}
      var w=c.width,h=c.height,e=api.energy();
      var dt=Math.min(0.05,(ts-last)/1000)||0.016; last=ts; cool-=dt;
      x.fillStyle='rgba(3,4,10,0.22)'; x.fillRect(0,0,w,h);
      if(e>0.72&&cool<=0){boom(w,h);if(Math.random()<0.4)boom(w,h);cool=0.5;}
      if(parts.length<40&&Math.random()<0.02)boom(w,h);
      for(var i=parts.length-1;i>=0;i--){
        var p=parts[i];
        p.px+=p.vx; p.py+=p.vy; p.vy+=0.06; p.life-=dt*0.7;
        if(p.life<=0){parts.splice(i,1);continue;}
        x.fillStyle='hsla('+p.hue+',100%,'+(50+p.life*30)+'%,'+p.life+')';
        x.beginPath(); x.arc(p.px,p.py,2.4,0,7); x.fill();
      }
    }
    requestAnimationFrame(loop);
  },
  stop: function(){ this._run=false; }
});
