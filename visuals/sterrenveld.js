registerVisual({
  name: 'Sterrenveld (warp)',
  start: function(el, api){
    var c=document.createElement('canvas');
    c.style.cssText='position:absolute;inset:0;width:100%;height:100%';
    el.appendChild(c);
    var x=c.getContext('2d'), self=this, stars=[];
    this._run=true;
    for(var i=0;i<260;i++)stars.push({sx:Math.random()*2-1,sy:Math.random()*2-1,z:Math.random()});
    function loop(ts){
      if(!self._run)return;
      requestAnimationFrame(loop);
      if(c.width!==el.clientWidth||c.height!==el.clientHeight){c.width=el.clientWidth;c.height=el.clientHeight;}
      var w=c.width,h=c.height,e=api.energy();
      x.fillStyle='rgba(2,3,8,0.4)'; x.fillRect(0,0,w,h);
      var speed=0.004+e*0.045, cx=w/2, cy=h/2;
      stars.forEach(function(st){
        var oz=st.z;
        st.z-=speed;
        if(st.z<=0.02){st.sx=Math.random()*2-1;st.sy=Math.random()*2-1;st.z=1;oz=1;}
        var px=cx+st.sx/st.z*cx*0.9, py=cy+st.sy/st.z*cy*0.9;
        var ox=cx+st.sx/oz*cx*0.9, oy=cy+st.sy/oz*cy*0.9;
        var b=(1-st.z);
        x.strokeStyle='hsla('+((ts/40+b*160)%360)+','+(40+e*60)+'%,'+(55+b*40)+'%,'+(0.3+b*0.7)+')';
        x.lineWidth=1+b*3;
        x.beginPath(); x.moveTo(ox,oy); x.lineTo(px,py); x.stroke();
      });
    }
    requestAnimationFrame(loop);
  },
  stop: function(){ this._run=false; }
});
