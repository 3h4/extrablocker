precision highp float;
uniform vec2 size;
uniform sampler2D land, lights, weather, switches;
uniform float hour, wind, weatherPhase, decl, rise, duration;
const float PI=3.14159265, rad=.01745329252, radius=2.85, focal=3.25;


mat2 turn(float t){float c=cos(t),s=sin(t);return mat2(c,s,-s,c);}
vec2 coord(vec2 p){return vec2((p.x+50.)*.01,(70.-p.y)*.02);}
vec2 clouds(vec2 pos){
 // Layered cloud cover, denser over the Atlantic.
 float atlantic=1.-smoothstep(-15.,-2.,pos.x);
 vec2 p=pos-vec2(wind*.45,0.);
 vec2 uv=vec2(p.x/360.+.5,.5-p.y/180.);
 float field=texture2D(weather,uv).r;
 // Bend the detail layers along the flow so their edges do not line up.
 vec2 flow=p+vec2(.55*sin(.42*p.y),1.2*sin(.24*p.x+.09*p.y));
 vec2 warp=texture2D(weather,flow*.014+vec2(.21,wind*.002)).gb-.5;
 float low=texture2D(weather,flow*vec2(.025,.034)+warp*.054).g;
 float grains=texture2D(weather,p*.13+warp*.064).g;

 // Break up broad Atlantic sheets with finer wisps and feather their edges.
 float wisps=texture2D(weather,flow*vec2(.047,.12)+warp*.055).b;
 float cloud=field*.62+low*.42+grains*.24+wisps*.21;
 // Local changes in moisture affect the edges of patches and their shadows.
 float moisture=sin(weatherPhase+flow.x*.83+low*5.)*
                cos(weatherPhase*.5+flow.y*1.24+warp.x*3.);
 cloud+=.052*moisture;
 vec2 upper=pos-vec2(wind*1.12,wind*.065)+warp*3.;
 upper.y+=1.65*sin(upper.x*.28+wind*.16);
 float ice=texture2D(weather,upper*vec2(.019,.052)).b;
 float veil=texture2D(weather,vec2(.5+upper.x/360.,.5-upper.y/180.)).r;
 float patches=mix(.68,.98,atlantic)*smoothstep(mix(.47,.445,atlantic),.86,cloud);
 float cirrus=mix(.40,.49,atlantic)*smoothstep(.45,.84,ice*.72+veil*.43-.025*moisture);
 return vec2(patches,cirrus);
}
void main(){
 vec2 uv=vec2(gl_FragCoord.x,size.y-gl_FragCoord.y)/size;
 float ratio=size.x/size.y,scale=max(1.,ratio/1.6);
 vec2 view=vec2(ratio,1.)/scale;
 float anchor=mix(.56,.735,smoothstep(.48,1.58,ratio));
 vec2 xy=(uv-vec2(anchor,.407))*view;
 xy.y=radius-xy.y;
 float depth=radius-length(xy);
 float angle=(hour-12.)*PI/12.;
 vec3 sun=vec3(-sin(angle)*cos(decl),sin(decl),cos(angle)*cos(decl));
 float phase=(hour-rise)/duration;
 float alt=sin(PI*clamp(phase,-.5,1.5));
 float day=smoothstep(-.17,.28,alt),gold=exp(-abs(alt)*7.);
 // A compressed apparent arc keeps both limb crossings in the composition.
 float sx=(mix(.84,.245,clamp(phase,0.,1.))-anchor)*view.x;
 // Scale the framed arc with noon elevation at the reference latitude.
 float peak=.29*(46.*rad+decl)/(46.*rad);
 float sy=sqrt(radius*radius-sx*sx)+alt*min(peak,.34)*view.y;
 vec2 beam=xy-vec2(sx,sy);
 float dist=length(beam)/view.y;
 float glare=exp(-dist*4.8);
 vec3 sunColor=mix(vec3(1.,.91,.73),vec3(1.,.49,.14),gold);
 float solar=smoothstep(-.085,.06,alt);
 float horizon=exp(-abs(depth)*23.);
 vec3 band=mix(vec3(.015,.17,.48),vec3(.37,.65,1.),day);
 vec3 warm=vec3(1.,.36,.055)*gold*glare;
 if(depth<0.){
  vec3 sky=mix(vec3(.009,.021,.058),vec3(.017,.048,.118),uv.y);
  sky+=day*vec3(.04,.18,.37)*exp(depth*5.5);
  sky+=band*exp(depth*mix(23.,14.,day))+vec3(.17,.57,.97)*exp(depth*128.);
  sky+=warm*(1.1*exp(depth*6.)+1.4*horizon);
  float ang=atan(beam.y,beam.x);
  float ray=.04*pow(abs(cos(ang*7.)),18.)+.015*pow(abs(sin(ang*23.)),8.);
  sky+=solar*sunColor*(.2*glare+exp(-dist*23.)*.92+exp(-dist*78.)+ray*exp(-dist*5.));
  float disc=(1.-smoothstep(.0175,.0195,dist))*smoothstep(-.08,0.,alt);
  sky+=vec3(1.,.99,.88)*disc;
  gl_FragColor=vec4(sky,1.);
  return;
 }
 float len=length(xy),d=length(vec2(1.,focal/radius));
 float a=asin(min(1.,d*len/length(vec2(focal,len))))-atan(len,focal);
 vec3 normal=vec3(xy*sin(a)/len,cos(a));
 normal.yz=turn(-10.*rad)*normal.yz;
 vec2 geo=vec2(atan(normal.x,normal.z),asin(normal.y))/rad+vec2(3.,0.);
 float mu=dot(normal,sun);
 float lit=smoothstep(-.115,.115,mu);
 vec2 map=coord(geo);
 vec3 terrain=texture2D(land,map).rgb;
 // Each population center switches its entire footprint at once, including cloud glow.
 vec3 packedTime=floor(texture2D(switches,map).rgb*255.+.5);
 float dawn=packedTime.r*16.+floor(packedTime.g/16.);
 float dusk=mod(packedTime.g,16.)*256.+packedTime.b;
 float minutes=hour*60.;
 bool streetLights=dusk>0. ? (minutes<dawn || minutes>=dusk) : mu<-.05;
 vec3 city=texture2D(lights,map).rgb*(streetLights ? 1. : 0.);
 float ocean=smoothstep(.02,.13,terrain.b-terrain.r);
 terrain=mix(terrain*1.14+vec3(.045,.047,.045),terrain*.6+vec3(.025,.115,.215),ocean);

 vec2 c=clouds(geo);
 vec2 offset=vec2(-sin(angle),sun.y-normal.y*mu);
 vec2 sh=clouds(geo+offset*(.065/(abs(mu)+.12)));
 vec3 electric=(city.r*vec3(1.38,.97,.56)+city.g*vec3(1.1,.55,.19)+city.b*vec3(.76,.38,.16));
 vec3 base=vec3(.009,.026,.067)+terrain*vec3(.052,.073,.12);
 vec3 ground=mix(base,terrain*(.62+.54*sqrt(max(0.,mu)))*(1.-sh.x*.41-sh.y*.24),lit);
 ground+=electric;
 vec3 edge=mix(vec3(.085,.135,.235),vec3(.99,.53,.29),smoothstep(-.145,.01,mu));
 vec3 low=mix(edge,vec3(.97,.991,1.),smoothstep(-.024,.22,mu));
 vec3 high=mix(edge,vec3(.99,.99,1.),smoothstep(-.07,.15,mu));
 float relief=clamp(.85+.5*(c.x-sh.x)+.14*c.x,.45,1.1);
 ground=mix(ground,low*relief+electric*.25+city.b*.24,c.x*.94);
 ground=mix(ground,high+electric*.24,c.y);
 ground=mix(ground,vec3(.07,.34,.77),day*(.10+.47*exp(-depth*8.)));
 // Daylight haze spreads farther over the ocean and along the limb.
 ground+=day*(ground*.16+vec3(.035,.075,.105)+ocean*vec3(.018,.056,.095));
 ground+=day*vec3(.21,.32,.44)*exp(-depth*8.);
 ground+=band*horizon*.79+vec3(.39,.66,.85)*exp(-depth*160.);
 ground+=warm*(.73*horizon+.42*exp(-depth*6.)) + solar*glare*vec3(.22,.15,.085);
 gl_FragColor=vec4(ground,1.);
}
